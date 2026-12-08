package server

import (
	"strings"
	"testing"

	"github.com/cvp2004/keyvee/api"
)

func TestPutGetDelete(t *testing.T) {
	tc, ctx := startCluster(t, 1), testContext(t)

	if err := tc.put(ctx, "x", "5"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if got, err := tc.get(ctx, "x"); err != nil || got != "5" {
		t.Fatalf("Get = %q, %v; want 5", got, err)
	}
	if err := tc.del(ctx, "x"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := tc.get(ctx, "x"); codeOf(err) != api.CodeNotFound {
		t.Fatalf("Get after Delete = %v, want NOT_FOUND", err)
	}
}

func TestInvalidRequestsReturnInvalidArgument(t *testing.T) {
	tc, ctx := startCluster(t, 1), testContext(t)
	s := tc.servers["n1"]
	_, errEmpty := s.Get(ctx, &api.GetRequest{Key: ""})
	_, errLong := s.Delete(ctx, &api.DeleteRequest{Key: strings.Repeat("k", api.MaxKeyLen+1)})
	_, errBig := s.Put(ctx, &api.PutRequest{Key: "k", Value: make([]byte, api.MaxValueLen+1)})

	for _, err := range []error{errEmpty, errLong, errBig} {
		if code := codeOf(err); code != api.CodeInvalidArgument {
			t.Errorf("code = %q, want INVALID_ARGUMENT (err %v)", code, err)
		}
	}
}

func TestWritesReplicateToEveryNode(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	if err := tc.put(ctx, "pikachu", "electric"); err != nil {
		t.Fatal(err)
	}
	// Every node applies the entry soon after commit; wait for each store.
	for _, id := range tc.ids {
		waitForValue(t, tc.servers[id], "pikachu", "electric")
	}
}

func TestFollowerRedirectsToLeader(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	if err := tc.put(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	leader := tc.leader()
	for _, id := range tc.ids {
		if id == leader {
			continue
		}
		waitForLeader(t, tc.servers[id], leader)
		_, err := tc.servers[id].Put(ctx, &api.PutRequest{Key: "k", Value: []byte("w")})
		var apiErr *api.Error
		if !asAPIError(err, &apiErr) || apiErr.Code != api.CodeNotLeader || apiErr.Leader != tc.addrs[leader] {
			t.Fatalf("Put on follower %s = %v, want NOT_LEADER with leader %s", id, err, tc.addrs[leader])
		}
	}
}

func TestClusterSurvivesLeaderCrash(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	if err := tc.put(ctx, "before", "1"); err != nil {
		t.Fatal(err)
	}
	leader := tc.leader()
	tc.kill(leader)

	if err := tc.put(ctx, "after", "2"); err != nil {
		t.Fatalf("Put after leader crash: %v", err)
	}
	for key, want := range map[string]string{"before": "1", "after": "2"} {
		if got, err := tc.get(ctx, key); err != nil || got != want {
			t.Fatalf("Get(%s) = %q, %v; want %q", key, got, err, want)
		}
	}
}
