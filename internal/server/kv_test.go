package server

import (
	"context"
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
	s := tc.node("n1")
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
		waitForValue(t, tc.node(id), "pikachu", "electric")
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
		waitForLeader(t, tc.node(id), leader)
		_, err := tc.node(id).Put(ctx, &api.PutRequest{Key: "k", Value: []byte("w")})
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

// TestRetryOfAnAppliedWriteIsIgnored replays a Put with the Seq it already
// used, after a newer write. Without sessions the replay would undo x=2.
func TestRetryOfAnAppliedWriteIsIgnored(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	write := func(value string, seq uint64) error {
		return tc.do(ctx, func(ctx context.Context, s *Server) error {
			_, err := s.Put(ctx, &api.PutRequest{Key: "x", Value: []byte(value),
				Session: api.Session{ClientID: "ash", Seq: seq, FirstPending: 1}})
			return err
		})
	}
	for _, w := range []struct {
		value string
		seq   uint64
	}{{"1", 1}, {"2", 2}, {"1", 1}} {
		if err := write(w.value, w.seq); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := tc.get(ctx, "x"); err != nil || got != "2" {
		t.Fatalf("x = %q, %v; want 2", got, err)
	}
}

func TestStatusReportsRoleAndLeader(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	if err := tc.put(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	leader := tc.leader()
	st, err := tc.node(leader).Status(ctx, &api.StatusRequest{})
	if err != nil || st.Role != "leader" || st.Leader != tc.addrs[leader] || st.AppliedIndex == 0 {
		t.Fatalf("leader Status = %+v, %v", st, err)
	}
}
