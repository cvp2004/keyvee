package raft

import "testing"

// startReadOn starts a ReadIndex round on id and returns its round number.
func (s *sim) startReadOn(id string) uint64 {
	s.t.Helper()
	c := s.nodes[id]
	if !c.canServeReads() {
		s.t.Fatalf("%s can't serve reads", id)
	}
	round, _ := c.startRead()
	s.afterStep(id)
	return round
}

func TestReadIndexConfirmsWithMajority(t *testing.T) {
	s := newSim(t, 3, 21)
	s.run(electionWindow)
	leader := s.leaderAmong(s.ids...)
	round := s.startReadOn(leader)
	s.run(3)
	if got := s.nodes[leader].confirmedRound(); got < round {
		t.Fatalf("confirmedRound = %d, want >= %d", got, round)
	}
}

// TestDeposedLeaderCannotConfirmRead is why reads need ReadIndex: a leader
// cut off from the majority still believes it leads, but must not serve a
// read, because the majority may have committed newer writes.
func TestDeposedLeaderCannotConfirmRead(t *testing.T) {
	s := newSim(t, 3, 22)
	s.run(electionWindow)
	old := s.leaderAmong(s.ids...)
	s.partition([]string{old}, s.others(old))
	round := s.startReadOn(old)
	s.run(electionWindow)

	if got := s.nodes[old].confirmedRound(); got >= round {
		t.Fatalf("isolated leader confirmed read round %d", round)
	}
}

func TestLeaderServesReadsOnlyAfterCommittingInItsTerm(t *testing.T) {
	s := newSim(t, 3, 23)
	s.run(electionWindow)
	leader := s.leaderAmong(s.ids...)
	others := s.others(leader)

	// Make a follower win the next term while the old leader is cut off,
	// then block its no-op from reaching anyone.
	s.partition([]string{leader}, others)
	s.nodes[others[0]].campaign()
	s.afterStep(others[0])
	s.run(3)
	if c := s.nodes[others[0]]; c.role == Leader {
		s.partition([]string{leader}, []string{others[0]}, []string{others[1]})
		if c.canServeReads() {
			t.Fatal("new leader can serve reads before its no-op commits")
		}
	}
	s.heal()
	s.run(electionWindow)
	if !s.nodes[s.leaderAmong(s.ids...)].canServeReads() {
		t.Fatal("leader still can't serve reads after its no-op could commit")
	}
}
