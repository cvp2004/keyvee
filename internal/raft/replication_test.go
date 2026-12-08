package raft

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

func TestProposalsAreAppliedOnEveryNodeInOrder(t *testing.T) {
	s := newSim(t, 3, 1)
	s.run(electionWindow)
	var want []string
	for i := range 100 {
		want = append(want, fmt.Sprint(i))
		if !s.propose(want[i]) {
			t.Fatal("no leader to propose to")
		}
	}
	s.run(electionWindow)
	for _, id := range s.ids {
		if got := s.appliedData(id); !slices.Equal(got, want) {
			t.Fatalf("%s applied %d entries %v..., want %d", id, len(got), got[:min(5, len(got))], len(want))
		}
	}
}

func TestFollowerReturnsErrNotLeader(t *testing.T) {
	s := newSim(t, 3, 2)
	s.run(electionWindow)
	follower := s.others(s.leaderAmong(s.ids...))[0]
	if _, _, err := s.nodes[follower].propose([]byte("x")); !errors.Is(err, ErrNotLeader) {
		t.Fatalf("follower propose error = %v, want ErrNotLeader", err)
	}
}

func TestNoCommitWithoutMajority(t *testing.T) {
	s := newSim(t, 3, 3)
	s.run(electionWindow)
	leader := s.leaderAmong(s.ids...)
	s.partition([]string{leader}, s.others(leader))
	s.proposeTo(leader, "lonely")
	s.run(testElectionTicks)
	if got := s.appliedData(leader); len(got) != 0 {
		t.Fatalf("isolated leader applied %v without a majority", got)
	}
}

// TestUncommittedEntriesOfDeposedLeaderAreReplaced is the Figure 7/8
// scenario: an isolated leader accepts writes it can't commit, the majority
// moves on, and after healing the old leader's log is overwritten.
func TestUncommittedEntriesOfDeposedLeaderAreReplaced(t *testing.T) {
	s := newSim(t, 5, 4)
	s.run(electionWindow)
	old := s.leaderAmong(s.ids...)
	rest := s.others(old)

	s.partition([]string{old}, rest)
	for i := range 5 {
		s.proposeTo(old, fmt.Sprintf("lost-%d", i))
	}
	s.run(electionWindow)
	newLeader := s.leaderAmong(rest...)
	for i := range 5 {
		s.proposeTo(newLeader, fmt.Sprintf("kept-%d", i))
	}

	s.heal()
	s.run(electionWindow)
	want := []string{"kept-0", "kept-1", "kept-2", "kept-3", "kept-4"}
	for _, id := range s.ids {
		if got := s.appliedData(id); !slices.Equal(got, want) {
			t.Fatalf("%s applied %v, want %v", id, got, want)
		}
	}
}

func TestLaggingFollowerCatchesUp(t *testing.T) {
	s := newSim(t, 3, 5)
	s.run(electionWindow)
	lagging := s.others(s.leaderAmong(s.ids...))[0]
	s.down[lagging] = true
	for i := range 3 * maxEntriesPerMessage {
		s.propose(fmt.Sprint(i))
	}
	s.run(testElectionTicks)
	s.down[lagging] = false
	s.run(electionWindow)

	if got, want := len(s.appliedData(lagging)), 3*maxEntriesPerMessage; got != want {
		t.Fatalf("lagging follower applied %d entries, want %d", got, want)
	}
}
