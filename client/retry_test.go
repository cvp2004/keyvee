package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cvp2004/keyvee/api"
)

// node is a fake server whose replies a test scripts with handler.
func node(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func replyError(w http.ResponseWriter, e api.Error) {
	w.WriteHeader(e.Code.HTTPStatus())
	_ = jsonEncode(w, api.ErrorResponse{Error: &e})
}

func TestClientFollowsLeaderHint(t *testing.T) {
	var leaderCalls atomic.Int32
	leader := node(t, func(w http.ResponseWriter, _ *http.Request) {
		leaderCalls.Add(1)
		_, _ = w.Write([]byte("{}"))
	})
	follower := node(t, func(w http.ResponseWriter, _ *http.Request) {
		replyError(w, api.Error{Code: api.CodeNotLeader, Message: "not me", Leader: leader})
	})

	c, _ := New([]string{follower})
	for range 3 {
		if err := c.Put(t.Context(), "k", []byte("v")); err != nil {
			t.Fatalf("Put: %v", err)
		}
	}
	if got := leaderCalls.Load(); got != 3 {
		t.Fatalf("leader got %d calls, want 3 (the client should remember the leader)", got)
	}
}

func TestClientSkipsDeadNodesAndRetriesUnavailable(t *testing.T) {
	var calls atomic.Int32
	flaky := node(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			replyError(w, api.Error{Code: api.CodeUnavailable, Message: "electing"})
			return
		}
		_, _ = w.Write([]byte("{}"))
	})
	dead := "127.0.0.1:1" // nothing listens on port 1

	c, _ := New([]string{dead, flaky})
	if err := c.Delete(t.Context(), "k"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}

func TestClientGivesUpWithErrTimeout(t *testing.T) {
	down := node(t, func(w http.ResponseWriter, _ *http.Request) {
		replyError(w, api.Error{Code: api.CodeUnavailable, Message: "no quorum"})
	})
	c, _ := New([]string{down})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	err := c.Put(ctx, "k", []byte("v"))
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("Put error = %v, want ErrTimeout", err)
	}
}

func TestClientDoesNotRetryDefiniteAnswers(t *testing.T) {
	var calls atomic.Int32
	n := node(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		replyError(w, api.Error{Code: api.CodeNotFound, Message: "no"})
	})
	c, _ := New([]string{n})
	if _, err := c.Get(t.Context(), "k"); !errors.Is(err, ErrNotFound) || calls.Load() != 1 {
		t.Fatalf("Get = %v after %d calls, want ErrNotFound after 1", err, calls.Load())
	}
}

func TestRetriesReuseTheSessionAndNewWritesAdvanceIt(t *testing.T) {
	var (
		mu   sync.Mutex
		seen []api.Session
	)
	var calls atomic.Int32
	n := node(t, func(w http.ResponseWriter, r *http.Request) {
		var req api.PutRequest
		decodeBody(t, r, &req)
		mu.Lock()
		seen = append(seen, req.Session)
		mu.Unlock()
		if calls.Add(1) == 1 {
			replyError(w, api.Error{Code: api.CodeUnavailable, Message: "reply lost"})
			return
		}
		_, _ = w.Write([]byte("{}"))
	})
	c, _ := New([]string{n})
	for range 2 {
		if err := c.Put(t.Context(), "k", []byte("v")); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 3 || seen[0] != seen[1] || seen[0].ClientID == "" {
		t.Fatalf("sessions = %+v, want a retry with an identical session", seen)
	}
	if seen[2].Seq != seen[0].Seq+1 || seen[2].FirstPending != seen[2].Seq {
		t.Fatalf("second write session = %+v, want seq %d with nothing older pending", seen[2], seen[0].Seq+1)
	}
}

func TestStatusReportsEachEndpoint(t *testing.T) {
	up := node(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"n1","role":"leader","term":3}`))
	})
	c, _ := New([]string{up, "127.0.0.1:1"})
	st := c.Status(t.Context())
	if len(st) != 2 || st[0].Role != "leader" || st[0].Term != 3 || st[0].Err != nil || st[1].Err == nil {
		t.Fatalf("Status = %+v", st)
	}
}
