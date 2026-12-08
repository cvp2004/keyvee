package server

import (
	"fmt"
	"testing"
)

func TestSingleNodeKeepsDataAcrossRestart(t *testing.T) {
	tc, ctx := startCluster(t, 1), testContext(t)
	if err := tc.put(ctx, "squirtle", "water"); err != nil {
		t.Fatal(err)
	}
	tc.kill("n1")
	tc.restart("n1")

	if got, err := tc.get(ctx, "squirtle"); err != nil || got != "water" {
		t.Fatalf("Get after restart = %q, %v; want water", got, err)
	}
}

// TestWholeClusterRestartKeepsData is a regression test: before ReadIndex, a
// leader elected after a full restart answered Get from its still-empty
// store, before re-applying the log, and reported committed keys missing.
func TestWholeClusterRestartKeepsData(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	for i := range 20 {
		if err := tc.put(ctx, fmt.Sprint("k", i), fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tc.del(ctx, "k7"); err != nil {
		t.Fatal(err)
	}
	for _, id := range tc.ids {
		tc.kill(id)
	}
	for _, id := range tc.ids {
		tc.restart(id)
	}

	if got, err := tc.get(ctx, "k19"); err != nil || got != "19" {
		t.Fatalf("Get(k19) after restart = %q, %v; want 19", got, err)
	}
	if _, err := tc.get(ctx, "k7"); err == nil {
		t.Fatal("deleted key k7 came back after restart")
	}
}

func TestRestartedFollowerCatchesUp(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	if err := tc.put(ctx, "a", "1"); err != nil {
		t.Fatal(err)
	}
	follower := tc.ids[0]
	if follower == tc.leader() {
		follower = tc.ids[1]
	}
	tc.kill(follower)
	if err := tc.put(ctx, "b", "2"); err != nil {
		t.Fatal(err)
	}
	tc.restart(follower)
	waitForValue(t, tc.servers[follower], "b", "2")
	waitForValue(t, tc.servers[follower], "a", "1")
}

func TestFollowerFarBehindCatchesUpBySnapshot(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	follower := tc.ids[0]
	if follower == tc.leader() {
		follower = tc.ids[1]
	}
	tc.kill(follower)
	for i := range 5 * testSnapshotEvery {
		if err := tc.put(ctx, fmt.Sprint("k", i), fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	tc.restart(follower)
	last := fmt.Sprint(5*testSnapshotEvery - 1)
	waitForValue(t, tc.servers[follower], "k"+last, last)
	waitForValue(t, tc.servers[follower], "k0", "0")
}
