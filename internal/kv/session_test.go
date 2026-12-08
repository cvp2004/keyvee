package kv

import "testing"

// from identifies a write: client ID, seq, first pending seq.
type from struct {
	client       string
	seq, pending uint64
}

func put(key, value string, f from) Command {
	return Command{Op: OpPut, Key: key, Value: []byte(value), ClientID: f.client, Seq: f.seq, FirstPending: f.pending}
}

func value(t *testing.T, s *Store, key string) string {
	t.Helper()
	v, err := s.Get(key)
	if err != nil {
		t.Fatalf("Get(%s): %v", key, err)
	}
	return string(v)
}

func applyAll(t *testing.T, s *Store, cmds ...Command) {
	t.Helper()
	for _, c := range cmds {
		if err := s.Apply(c); err != nil {
			t.Fatal(err)
		}
	}
}

// TestRetriedWriteIsNotAppliedTwice is the lost-reply case: a client's
// Put x=1 commits, the reply is lost, the client's next write commits, and
// then the retry of x=1 arrives. Applying it again would undo x=2.
func TestRetriedWriteIsNotAppliedTwice(t *testing.T) {
	s := New()
	applyAll(t, s,
		put("x", "1", from{"c", 1, 1}),
		put("x", "2", from{"c", 2, 1}),
		put("x", "1", from{"c", 1, 1}), // the retry
	)
	if got := value(t, s, "x"); got != "2" {
		t.Fatalf("x = %s, want 2", got)
	}
}

func TestConcurrentRequestsCommittingOutOfOrderBothApply(t *testing.T) {
	s := New()
	applyAll(t, s, put("b", "2", from{"c", 2, 1}), put("a", "1", from{"c", 1, 1}))
	if value(t, s, "a") != "1" || value(t, s, "b") != "2" {
		t.Fatal("seq 1 was dropped because seq 2 committed first")
	}
}

func TestSessionsForgetAcknowledgedSeqs(t *testing.T) {
	s := New()
	applyAll(t, s, put("a", "1", from{"c", 1, 1}), put("a", "2", from{"c", 2, 1}), put("a", "3", from{"c", 3, 3}))
	if got := len(s.sessions["c"].Applied); got != 1 {
		t.Fatalf("session keeps %d seqs, want 1 (only seq 3)", got)
	}
	applyAll(t, s, put("a", "stale", from{"c", 2, 1})) // below FirstPending: a duplicate
	if got := value(t, s, "a"); got != "3" {
		t.Fatalf("a = %s, want 3", got)
	}
}

func TestWritesWithoutClientIDAlwaysApply(t *testing.T) {
	s := New()
	applyAll(t, s, put("a", "1", from{"", 0, 0}), put("a", "2", from{"", 0, 0}), put("a", "1", from{"", 0, 0}))
	if got := value(t, s, "a"); got != "1" {
		t.Fatalf("a = %s, want 1", got)
	}
}

func TestSnapshotKeepsSessions(t *testing.T) {
	src := New()
	applyAll(t, src, put("x", "1", from{"c", 1, 1}), put("x", "2", from{"c", 2, 1}))
	snap, err := src.Snapshot()()
	if err != nil {
		t.Fatal(err)
	}
	dst := New()
	if err := dst.Restore(snap); err != nil {
		t.Fatal(err)
	}
	applyAll(t, dst, put("x", "1", from{"c", 1, 1}))
	if got := value(t, dst, "x"); got != "2" {
		t.Fatalf("after restore, retry was re-applied: x = %s", got)
	}
}
