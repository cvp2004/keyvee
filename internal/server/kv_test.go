package server

import (
	"context"
	"fmt"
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
	if err := tc.put(ctx, "name", "alice"); err != nil {
		t.Fatal(err)
	}
	// Every node applies the entry soon after commit; wait for each store.
	for _, id := range tc.ids {
		waitForValue(t, tc.node(id), "name", "alice")
	}
}

// followers returns the IDs of every node but the leader, once each of them
// knows who the leader is.
func (tc *testCluster) followers(t *testing.T) []string {
	t.Helper()
	leader := tc.leader()
	var out []string
	for _, id := range tc.ids {
		if id != leader {
			waitForLeader(t, tc.node(id), leader)
			out = append(out, id)
		}
	}
	return out
}

func TestWriteThroughOneFollowerReadThroughAnother(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	if err := tc.put(ctx, "warmup", "1"); err != nil {
		t.Fatal(err)
	}
	f := tc.followers(t)
	writer, reader := tc.node(f[0]), tc.node(f[1])

	if _, err := writer.Put(ctx, &api.PutRequest{Key: "name", Value: []byte("alice")}); err != nil {
		t.Fatalf("Put on follower %s: %v", f[0], err)
	}
	resp, err := reader.Get(ctx, &api.GetRequest{Key: "name"})
	if err != nil || string(resp.Value) != "alice" {
		t.Fatalf("Get on follower %s = %v, %v; want alice", f[1], resp, err)
	}
	if _, err := reader.Delete(ctx, &api.DeleteRequest{Key: "name"}); err != nil {
		t.Fatalf("Delete on follower %s: %v", f[1], err)
	}
	if _, err := writer.Get(ctx, &api.GetRequest{Key: "name"}); codeOf(err) != api.CodeNotFound {
		t.Fatalf("Get after Delete on follower %s: %v, want NOT_FOUND", f[0], err)
	}
}

// A follower read must see every write the leader acknowledged before the
// read began, even though the follower may not have applied it yet.
func TestFollowerReadSeesEveryAcknowledgedWrite(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	if err := tc.put(ctx, "warmup", "1"); err != nil {
		t.Fatal(err)
	}
	leader, follower := tc.node(tc.leader()), tc.node(tc.followers(t)[0])
	for i := range 200 {
		want := fmt.Sprint(i)
		if _, err := leader.Put(ctx, &api.PutRequest{Key: "k", Value: []byte(want)}); err != nil {
			t.Fatal(err)
		}
		resp, err := follower.Get(ctx, &api.GetRequest{Key: "k"})
		if err != nil || string(resp.Value) != want {
			t.Fatalf("write %d: follower Get = %v, %v; want %s", i, resp, err, want)
		}
	}
}

// The forwarding endpoints never forward: a follower answers NOT_LEADER.
func TestForwardedRequestsAreNotForwardedAgain(t *testing.T) {
	tc, ctx := startCluster(t, 3), testContext(t)
	if err := tc.put(ctx, "warmup", "1"); err != nil {
		t.Fatal(err)
	}
	follower := leaderOnly{tc.node(tc.followers(t)[0])}
	if _, err := follower.Put(ctx, &api.PutRequest{Key: "k", Value: []byte("v")}); codeOf(err) != api.CodeNotLeader {
		t.Fatalf("forwarded Put on a follower = %v, want NOT_LEADER", err)
	}
	if _, err := follower.ReadIndex(ctx, nil); codeOf(err) != api.CodeNotLeader {
		t.Fatalf("ReadIndex on a follower = %v, want NOT_LEADER", err)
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
