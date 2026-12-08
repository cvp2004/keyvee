package kv

import (
	"encoding/json"
	"fmt"
)

// Op is the kind of change a Command makes.
type Op string

// Operations a Command can carry.
const (
	OpPut    Op = "put"
	OpDelete Op = "delete"
)

// Command is one write, as stored in the replicated log. ClientID, Seq and
// FirstPending are optional; when ClientID is set, Apply runs the command at
// most once per (ClientID, Seq).
type Command struct {
	Op           Op     `json:"op"`
	Key          string `json:"key"`
	Value        []byte `json:"value,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	Seq          uint64 `json:"seq,omitempty"`
	FirstPending uint64 `json:"first_pending,omitempty"`
}

// Encode returns the bytes stored in a log entry for c.
func (c Command) Encode() ([]byte, error) {
	return json.Marshal(c)
}

// DecodeCommand parses bytes produced by Command.Encode.
func DecodeCommand(data []byte) (Command, error) {
	var c Command
	if err := json.Unmarshal(data, &c); err != nil {
		return Command{}, fmt.Errorf("decode command: %w", err)
	}
	return c, nil
}

// Apply runs c against the store, unless c is a duplicate of a command from
// the same client that was already applied (see session.go). It is
// deterministic: every node that applies the same commands in the same
// order ends with the same state. It returns an error only for an unknown Op.
func (s *Store) Apply(c Command) error {
	if c.Op != OpPut && c.Op != OpDelete {
		return fmt.Errorf("unknown op %q", c.Op)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sessions.admit(c.ClientID, c.Seq, c.FirstPending) {
		return nil
	}
	if c.Op == OpPut {
		s.set(c.Key, c.Value)
	} else {
		delete(s.data, c.Key)
	}
	return nil
}
