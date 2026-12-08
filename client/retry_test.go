package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
