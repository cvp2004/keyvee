package raft

import "slices"

// maxEntriesPerMessage caps one AppendEntries, so a lagging follower catches
// up in bounded steps instead of one huge message.
const maxEntriesPerMessage = 64

// broadcastAppend sends AppendEntries to every peer. With nothing new to
// send it is a heartbeat: it asserts leadership and carries commitIndex.
func (c *core) broadcastAppend() {
	for _, p := range c.peers {
		c.sendAppend(p)
	}
}

// sendAppend sends p the entries from nextIndex[p] onwards.
func (c *core) sendAppend(p string) {
	prev := c.nextIndex[p] - 1
	if prev < c.log.entries[0].Index {
		c.sendSnapshot(p)
		return
	}
	prevTerm, _ := c.log.term(prev)
	c.send(Message{
		Type:         MsgAppendEntries,
		To:           p,
		PrevLogIndex: prev,
		PrevLogTerm:  prevTerm,
		Entries:      c.log.slice(prev+1, maxEntriesPerMessage),
		LeaderCommit: c.commitIndex,
		Round:        c.readRound,
	})
}

// handleAppendEntries is the follower side of §5.3.
func (c *core) handleAppendEntries(m Message) {
	// A candidate that hears from the leader of its own term steps down (§5.2).
	c.becomeFollower(m.Term, m.From)
	m = c.skipSnapshotted(m)

	if t, ok := c.log.term(m.PrevLogIndex); !ok || t != m.PrevLogTerm {
		c.send(Message{Type: MsgAppendEntriesReply, To: m.From, ConflictIndex: c.conflictIndex(m.PrevLogIndex), Round: m.Round})
		return
	}
	c.appendFromLeader(m.Entries)

	lastNew := m.PrevLogIndex + uint64(len(m.Entries))
	if m.LeaderCommit > c.commitIndex {
		c.commitIndex = min(m.LeaderCommit, lastNew)
	}
	c.send(Message{Type: MsgAppendEntriesReply, To: m.From, Success: true, MatchIndex: lastNew, Round: m.Round})
}

// conflictIndex tells the leader where to retry after a failed consistency
// check at prevLogIndex: just past our log if it's too short, otherwise the
// start of the conflicting term.
func (c *core) conflictIndex(prevLogIndex uint64) uint64 {
	if prevLogIndex > c.log.lastIndex() {
		return c.log.lastIndex() + 1
	}
	return max(c.log.firstIndexOfTerm(prevLogIndex), c.commitIndex+1)
}

// appendFromLeader adds entries after a successful consistency check. An
// existing entry that conflicts is deleted with everything after it; entries
// we already have are kept, so a delayed message can't truncate newer ones.
func (c *core) appendFromLeader(entries []Entry) {
	for i, e := range entries {
		t, ok := c.log.term(e.Index)
		if ok && t == e.Term {
			continue
		}
		if ok {
			if e.Index <= c.commitIndex {
				panic("raft: leader tried to overwrite a committed entry")
			}
			c.log.truncateAfter(e.Index - 1)
		}
		c.appendEntries(entries[i:]...)
		return
	}
}

// handleAppendReply is the leader side of §5.3.
func (c *core) handleAppendReply(m Message) {
	if c.role != Leader {
		return
	}
	p := m.From
	// Any reply in our term, even a rejection, shows p accepted us as leader.
	c.recordAck(p, m.Round)
	c.recentlyActive[p] = true
	delete(c.snapshotInFlight, p)
	if !m.Success {
		// Only move backwards: a stale reject must not undo progress.
		if m.ConflictIndex < c.nextIndex[p] {
			c.nextIndex[p] = max(m.ConflictIndex, c.matchIndex[p]+1)
			c.sendAppend(p)
		}
		return
	}
	if m.MatchIndex > c.matchIndex[p] {
		c.matchIndex[p] = m.MatchIndex
		c.nextIndex[p] = m.MatchIndex + 1
		c.maybeCommit()
	}
	if c.nextIndex[p] <= c.log.lastIndex() {
		c.sendAppend(p) // more to send: don't wait for the next heartbeat
	}
}

// maybeCommit advances commitIndex to the highest index stored on a majority,
// if that entry is from the current term (§5.3, §5.4.2).
func (c *core) maybeCommit() {
	matched := []uint64{c.log.lastIndex()}
	for _, p := range c.peers {
		matched = append(matched, c.matchIndex[p])
	}
	slices.Sort(matched)
	n := matched[len(matched)-c.quorum()]
	if t, _ := c.log.term(n); n > c.commitIndex && t == c.currentTerm {
		c.commitIndex = n
	}
}

// skipSnapshotted drops entries this node has already compacted into its
// snapshot. They are committed, so they match the leader's (§5.4), and the
// consistency check moves to the snapshot's last entry.
func (c *core) skipSnapshotted(m Message) Message {
	sentinel := c.log.entries[0]
	if m.PrevLogIndex >= sentinel.Index {
		return m
	}
	skip := min(sentinel.Index-m.PrevLogIndex, uint64(len(m.Entries)))
	m.Entries = m.Entries[skip:]
	m.PrevLogIndex, m.PrevLogTerm = sentinel.Index, sentinel.Term
	return m
}
