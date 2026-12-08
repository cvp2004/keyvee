package raft

// compact replaces the log up to and including index with snapshot data,
// the state machine's state after applying index (§7). It ignores an index
// already covered by the current snapshot or not yet applied.
func (c *core) compact(index uint64, data []byte) {
	if index <= c.log.entries[0].Index || index > c.lastApplied {
		return
	}
	c.log.compact(index)
	c.snapshot = data
	c.unsavedSnapshot = true
}

// sendSnapshot sends p the snapshot, because the entries it needs next have
// been compacted away. While one is in flight, p gets heartbeats instead, so
// its election timer keeps resetting without resending a large snapshot.
func (c *core) sendSnapshot(p string) {
	sentinel := c.log.entries[0]
	if c.snapshotInFlight[p] > 0 {
		c.send(Message{
			Type:         MsgAppendEntries,
			To:           p,
			PrevLogIndex: sentinel.Index,
			PrevLogTerm:  sentinel.Term,
			LeaderCommit: c.commitIndex,
			Round:        c.readRound,
		})
		return
	}
	c.snapshotInFlight[p] = c.electionTicks
	c.send(Message{
		Type:  MsgInstallSnapshot,
		To:    p,
		Round: c.readRound,
		Snapshot: &Snapshot{
			LastIncludedIndex: sentinel.Index,
			LastIncludedTerm:  sentinel.Term,
			Data:              c.snapshot,
		},
	})
}

// handleInstallSnapshot is the follower side of §7.
func (c *core) handleInstallSnapshot(m Message) {
	c.becomeFollower(m.Term, m.From)
	s := m.Snapshot
	if s == nil {
		return
	}
	reply := Message{Type: MsgAppendEntriesReply, To: m.From, Success: true, MatchIndex: s.LastIncludedIndex, Round: m.Round}
	if s.LastIncludedIndex <= c.commitIndex {
		// Everything it covers is already committed here, so it matches.
		c.send(reply)
		return
	}
	if t, ok := c.log.term(s.LastIncludedIndex); ok && t == s.LastIncludedTerm {
		c.log.compact(s.LastIncludedIndex) // §7: keep the entries that follow it
	} else {
		c.log.reset(s.LastIncludedIndex, s.LastIncludedTerm)
	}
	c.snapshot = s.Data
	c.unsavedSnapshot = true
	c.snapshotToApply = true
	c.commitIndex = s.LastIncludedIndex
	c.lastApplied = s.LastIncludedIndex
	c.send(reply)
}
