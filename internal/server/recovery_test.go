package server

import (
	"testing"
)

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
