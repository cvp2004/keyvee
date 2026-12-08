package raft

import (
	"fmt"
	"slices"
	"testing"
)

func TestFollowerBehindCompactedLogCatchesUpBySnapshot(t *testing.T) {
	s := newSim(t, 3, 31)
	s.snapshotEvery = 10
	s.run(electionWindow)
	leader := s.leaderAmong(s.ids...)
	lagging := s.others(leader)[0]
	s.crash(lagging)

	var want []string
	for i := range 100 {
		want = append(want, fmt.Sprint(i))
		s.proposeTo(leader, want[i])
		s.run(1)
	}
	s.run(testElectionTicks)
	if first := s.nodes[leader].log.firstIndex(); first < 50 {
		t.Fatalf("leader log still starts at %d; expected compaction", first)
	}

	s.restart(lagging)
	s.run(electionWindow)
	if got := s.appliedData(lagging); !slices.Equal(got, want) {
		t.Fatalf("lagging follower has %d values, want %d", len(got), len(want))
	}
}

func TestRestartRecoversFromSnapshotAndWAL(t *testing.T) {
	s := newSim(t, 1, 32)
	s.snapshotEvery = 7
	s.run(electionWindow)
	var want []string
	for i := range 30 {
		want = append(want, fmt.Sprint(i))
		s.proposeTo("n1", want[i])
	}
	s.run(3)
	s.crash("n1")
	s.restart("n1")
	// Snapshot covers the start; the WAL holds the rest until the next commit.
	s.run(electionWindow)

	if got := s.appliedData("n1"); !slices.Equal(got, want) {
		t.Fatalf("after restart applied %v, want %v", got, want)
	}
	if s.nodes["n1"].log.firstIndex() == 1 {
		t.Fatal("log was never compacted")
	}
}
