package raft

// campaign starts an election for the next term (§5.2).
func (c *core) campaign() {
	c.role = Candidate
	c.currentTerm++
	c.votedFor = c.id
	c.markHardStateChanged()
	c.leader = ""
	c.votes = map[string]bool{c.id: true}
	c.resetElectionTimer()
	c.logger.Info("became candidate", "term", c.currentTerm)

	if len(c.votes) >= c.quorum() {
		c.becomeLeader()
		return
	}
	for _, p := range c.peers {
		c.send(Message{
			Type:         MsgRequestVote,
			To:           p,
			LastLogIndex: c.log.lastIndex(),
			LastLogTerm:  c.log.lastTerm(),
		})
	}
}

// handleRequestVote grants a vote at most once per term, and only to a
// candidate whose log is at least as up-to-date as ours (§5.2, §5.4.1).
func (c *core) handleRequestVote(m Message) {
	canVote := c.votedFor == "" || c.votedFor == m.From
	granted := canVote && c.log.isUpToDate(m.LastLogIndex, m.LastLogTerm)
	if granted {
		c.votedFor = m.From
		c.markHardStateChanged()
		// Granting a vote is the only way a follower defers its own candidacy.
		c.resetElectionTimer()
	}
	c.send(Message{Type: MsgRequestVoteReply, To: m.From, VoteGranted: granted})
}

func (c *core) handleVoteReply(m Message) {
	if c.role != Candidate || !m.VoteGranted {
		return
	}
	c.votes[m.From] = true
	if len(c.votes) >= c.quorum() {
		c.becomeLeader()
	}
}
