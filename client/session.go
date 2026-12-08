package client

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/cvp2004/keyvee/api"
)

// newClientID returns a random ID that names this Client's session.
func newClientID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	return hex.EncodeToString(b)
}

// begin starts a write: it returns the session fields to send, which stay
// the same on every retry. Call finish with the result when it's done.
func (c *Client) begin() api.Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastSeq++
	seq := c.lastSeq
	c.pending[seq] = struct{}{}
	first := seq
	for p := range c.pending {
		first = min(first, p)
	}
	return api.Session{ClientID: c.id, Seq: seq, FirstPending: first}
}

// finish marks a write as answered, so later writes stop protecting it.
func (c *Client) finish(s api.Session) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, s.Seq)
}
