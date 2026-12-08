package raft

import (
	"fmt"
	"slices"
	"testing"
)

func TestRestartedNodeRemembersTermVoteAndLog(t *testing.T) {
	s := newSim(t, 3, 11)
	s.run(electionWindow)
	leader := s.leaderAmong(s.ids...)
	s.proposeTo(leader, "a")
	s.run(testElectionTicks)

	for _, id := range s.ids {
		before := s.nodes[id]
		s.crash(id)
		s.restart(id)
		after := s.nodes[id]
		if after.currentTerm != before.currentTerm || after.votedFor != before.votedFor ||
			!sameEntries(after.log.entries, before.log.entries) {
			t.Fatalf("%s after restart: term %d vote %q log %v; before: term %d vote %q log %v", id,
				after.currentTerm, after.votedFor, after.log.entries,
				before.currentTerm, before.votedFor, before.log.entries)
		}
	}
}

// TestRestartedNodeDoesNotVoteTwiceInATerm: if votedFor were lost in a crash,
// a node could vote for two candidates in one term and elect two leaders.
func TestRestartedNodeDoesNotVoteTwiceInATerm(t *testing.T) {
	s := newSim(t, 3, 12)
	voter := s.nodes["n1"]
	voter.step(Message{Type: MsgRequestVote, From: "n2", To: "n1", Term: 5})
	s.afterStep("n1")

	s.crash("n1")
	s.restart("n1")
	s.nodes["n1"].step(Message{Type: MsgRequestVote, From: "n3", To: "n1", Term: 5})
	for _, m := range s.nodes["n1"].takeMsgs() {
		if m.Type == MsgRequestVoteReply && m.VoteGranted {
			t.Fatal("restarted node granted a second vote in term 5")
		}
	}
}

func TestClusterRecoversAfterEveryNodeRestarts(t *testing.T) {
	s := newSim(t, 3, 13)
	s.run(electionWindow)
	for i := range 10 {
		s.propose(fmt.Sprint(i))
	}
	s.run(testElectionTicks)
	for _, id := range s.ids {
		s.crash(id)
	}
	for _, id := range s.ids {
		s.restart(id)
	}
	s.run(electionWindow)
	s.propose("after")
	s.run(electionWindow)

	want := []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "after"}
	for _, id := range s.ids {
		if got := s.appliedData(id); !slices.Equal(got, want) {
			t.Fatalf("%s re-applied %v, want %v", id, got, want)
		}
	}
}

func sameEntries(a, b []Entry) bool {
	return slices.EqualFunc(a, b, func(x, y Entry) bool {
		return x.Index == y.Index && x.Term == y.Term && string(x.Data) == string(y.Data)
	})
}
