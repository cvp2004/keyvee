package raft

import "testing"

// electionWindow is enough ticks for an election to finish, even with a
// split vote or two.
const electionWindow = 10 * testElectionTicks

func TestSingleNodeElectsItself(t *testing.T) {
	s := newSim(t, 1, 1)
	s.run(electionWindow)
	s.leaderAmong("n1")
}

func TestClusterElectsOneLeaderEveryoneFollows(t *testing.T) {
	for seed := range uint64(20) {
		s := newSim(t, 5, seed)
		s.run(electionWindow)
		leader := s.leaderAmong(s.ids...)
		term := s.nodes[leader].currentTerm
		for _, id := range s.others(leader) {
			if c := s.nodes[id]; c.leader != leader || c.currentTerm != term {
				t.Fatalf("seed %d: %s follows %q in term %d, want %s in term %d",
					seed, id, c.leader, c.currentTerm, leader, term)
			}
		}
	}
}

func TestLeaderStaysLeaderWhileHeartbeatsArrive(t *testing.T) {
	s := newSim(t, 3, 7)
	s.run(electionWindow)
	leader := s.leaderAmong(s.ids...)
	term := s.nodes[leader].currentTerm

	s.run(electionWindow * 5)
	if got := s.leaderAmong(s.ids...); got != leader || s.nodes[got].currentTerm != term {
		t.Fatalf("leadership changed from %s/%d to %s/%d without a fault",
			leader, term, got, s.nodes[got].currentTerm)
	}
}

func TestMajorityReelectsWhenLeaderIsPartitioned(t *testing.T) {
	s := newSim(t, 3, 3)
	s.run(electionWindow)
	old := s.leaderAmong(s.ids...)

	rest := s.others(old)
	s.partition([]string{old}, rest)
	s.run(electionWindow)
	newLeader := s.leaderAmong(rest...)

	s.heal()
	s.run(electionWindow)
	if leaders := s.leaders(); len(leaders) != 1 {
		t.Fatalf("after heal: leaders = %v, want exactly one", leaders)
	}
	if s.nodes[old].role == Leader && s.nodes[old].currentTerm <= s.nodes[newLeader].currentTerm {
		t.Fatalf("old leader %s did not step down", old)
	}
}

func TestNoLeaderWithoutQuorum(t *testing.T) {
	s := newSim(t, 3, 5)
	s.partition([]string{"n1"}, []string{"n2"}, []string{"n3"})
	s.run(electionWindow)
	if leaders := s.leaders(); len(leaders) != 0 {
		t.Fatalf("leaders = %v with no majority anywhere, want none", leaders)
	}
}

func TestElectionsSurviveDropsAndDelays(t *testing.T) {
	for seed := range uint64(20) {
		s := newSim(t, 5, seed)
		s.dropRate = 0.1
		s.maxDelay = 3
		s.run(electionWindow * 3)
		if len(s.leaders()) == 0 {
			t.Fatalf("seed %d: no leader after %d ticks of a lossy network", seed, s.now)
		}
	}
}

func TestIsolatedLeaderStepsDown(t *testing.T) {
	s := newSim(t, 3, 9)
	s.run(electionWindow)
	old := s.leaderAmong(s.ids...)
	s.partition([]string{old}, s.others(old))
	s.run(3 * testElectionTicks)
	if s.nodes[old].role == Leader {
		t.Fatalf("leader %s kept leading for %d ticks without a quorum", old, 3*testElectionTicks)
	}
}
