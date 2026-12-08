package raft

import "slices"

// ReadIndex (Raft dissertation §6.4) serves reads without writing to the log:
//
//  1. The leader waits until it has committed an entry of its own term, so
//     its commitIndex covers every write acknowledged by an earlier leader.
//  2. It records readIndex = commitIndex and starts a new round of
//     heartbeats tagged with a round number.
//  3. Once a majority echoes that round, it was still the leader when the
//     read arrived: no other leader could have committed anything newer.
//  4. The read is answered after the state machine applies readIndex.

// canServeReads reports whether this node is a leader that has committed
// an entry of its current term (step 1).
func (c *core) canServeReads() bool {
	t, _ := c.log.term(c.commitIndex)
	return c.role == Leader && t == c.currentTerm
}

// startRead begins a ReadIndex round (step 2). Caller must check
// canServeReads first.
func (c *core) startRead() (round, readIndex uint64) {
	c.readRound++
	c.broadcastAppend()
	return c.readRound, c.commitIndex
}

// confirmedRound returns the highest round a majority, this node included,
// has acknowledged (step 3).
func (c *core) confirmedRound() uint64 {
	rounds := []uint64{c.readRound}
	for _, p := range c.peers {
		rounds = append(rounds, c.acks[p])
	}
	slices.Sort(rounds)
	return rounds[len(rounds)-c.quorum()]
}

// recordAck notes that peer p acknowledged round, in any AppendEntries reply.
func (c *core) recordAck(p string, round uint64) {
	c.acks[p] = max(c.acks[p], round)
}
