package raft

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"testing"
)

// seeds returns the seeds a randomized test runs: 0..n-1, or only the one in
// $KEYVEE_SEED, to replay a failure exactly:
//
//	KEYVEE_SEED=17 go test ./internal/raft -run TestRandomFaults -v
func seeds(t *testing.T, n uint64) []uint64 {
	t.Helper()
	if env := os.Getenv("KEYVEE_SEED"); env != "" {
		seed, err := strconv.ParseUint(env, 10, 64)
		if err != nil {
			t.Fatalf("bad KEYVEE_SEED %q: %v", env, err)
		}
		return []uint64{seed}
	}
	var out []uint64
	for i := range n {
		out = append(out, i)
	}
	return out
}

// TestRandomFaultsNeverBreakSafety runs many seeds of a network that drops,
// duplicates, delays and reorders messages, with partitions, crashes,
// restarts, snapshots and a steady stream of writes. The simulator checks
// election safety and state machine safety after every tick. At the end,
// once healed, the cluster must accept a write and every node must have
// applied the same entries.
func TestRandomFaultsNeverBreakSafety(t *testing.T) {
	for _, seed := range seeds(t, 50) {
		s := newSim(t, 5, seed)
		s.dropRate, s.dupRate, s.maxDelay, s.snapshotEvery = 0.05, 0.05, 4, 8
		for round := range 40 {
			if round%10 == 0 {
				s.partition(randomPartition(s)...)
			}
			crashAndRestartOne(s, round)
			s.propose(fmt.Sprintf("s%d-r%d", seed, round))
			s.run(testElectionTicks / 2)
		}
		healAll(s)
		requireConverged(t, s, seed)
	}
}

// TestLeaderThatCanSendButNotReceive: the leader's heartbeats still arrive,
// so followers never time out, but it never hears replies and can't commit.
// Check-quorum makes it step down so the cluster can move on.
func TestLeaderThatCanSendButNotReceive(t *testing.T) {
	for _, seed := range seeds(t, 10) {
		s := newSim(t, 3, seed)
		s.run(electionWindow)
		old := s.leaderAmong(s.ids...)
		for _, p := range s.others(old) {
			s.blocked[[2]string{p, old}] = true
		}
		s.run(5 * testElectionTicks)
		if !s.proposeUntilAccepted("after", 20) {
			t.Fatalf("seed %d: no leader accepted a write with %s deaf", seed, old)
		}
		s.run(electionWindow)
		for _, id := range s.others(old) {
			if !slices.Contains(s.appliedData(id), "after") {
				t.Fatalf("seed %d: %s never applied a write made while %s was deaf", seed, id, old)
			}
		}
	}
}

func TestRollingRestartsKeepTheClusterWriting(t *testing.T) {
	s := newSim(t, 3, 41)
	s.snapshotEvery = 5
	s.run(electionWindow)
	var want []string
	for round, id := range slices.Repeat(s.ids, 3) {
		s.crash(id)
		v := fmt.Sprint(round)
		if !s.proposeUntilAccepted(v, 20) {
			t.Fatalf("round %d: no leader with %s down", round, id)
		}
		want = append(want, v)
		s.run(testElectionTicks)
		s.restart(id)
		s.run(testElectionTicks)
	}
	s.run(electionWindow)
	for _, id := range s.ids {
		if got := s.appliedData(id); !slices.Equal(got, want) {
			t.Fatalf("%s applied %v, want %v", id, got, want)
		}
	}
}

// proposeUntilAccepted retries a proposal like a client would, running the
// cluster between attempts. A proposal accepted by a leader that then loses
// its quorum may never commit, so callers check what was applied.
func (s *sim) proposeUntilAccepted(data string, attempts int) bool {
	for range attempts {
		if s.propose(data) {
			return true
		}
		s.run(testElectionTicks)
	}
	return false
}

func healAll(s *sim) {
	s.heal()
	clear(s.blocked)
	s.dropRate, s.dupRate = 0, 0
	for _, id := range s.ids {
		if s.down[id] {
			s.restart(id)
		}
	}
	s.run(electionWindow)
}

func requireConverged(t *testing.T, s *sim, seed uint64) {
	t.Helper()
	if !s.proposeUntilAccepted("final", 10) {
		t.Fatalf("seed %d: no leader after healing", seed)
	}
	s.run(electionWindow)
	want := s.appliedData(s.ids[0])
	if !slices.Contains(want, "final") {
		t.Fatalf("seed %d: cluster did not recover: \"final\" never applied", seed)
	}
	for _, id := range s.ids[1:] {
		if got := s.appliedData(id); !slices.Equal(got, want) {
			t.Fatalf("seed %d: %s applied %d entries, %s applied %d", seed, id, len(got), s.ids[0], len(want))
		}
	}
}

// randomPartition splits the cluster into two random groups.
func randomPartition(s *sim) [][]string {
	var a, b []string
	for _, id := range s.ids {
		if s.rng.IntN(2) == 0 {
			a = append(a, id)
		} else {
			b = append(b, id)
		}
	}
	return [][]string{a, b}
}

// crashAndRestartOne crashes a random node every 7th round and restarts it
// 3 rounds later. At most one node is down at a time.
func crashAndRestartOne(s *sim, round int) {
	switch round % 7 {
	case 0:
		s.crash(s.ids[s.rng.IntN(len(s.ids))])
	case 3:
		for _, id := range s.ids {
			if s.down[id] {
				s.restart(id)
			}
		}
	}
}
