package raft

// broadcastAppend sends AppendEntries to every peer. In stage 1 these are
// heartbeats only: they assert leadership and reset followers' timers.
func (c *core) broadcastAppend() {
	for _, p := range c.peers {
		c.send(Message{Type: MsgAppendEntries, To: p})
	}
}

// handleAppendEntries accepts the sender as leader of the current term.
func (c *core) handleAppendEntries(m Message) {
	// A candidate that hears from the leader of its own term steps down (§5.2).
	c.becomeFollower(m.Term, m.From)
	c.send(Message{Type: MsgAppendEntriesReply, To: m.From, Success: true})
}

func (c *core) handleAppendReply(Message) {}
