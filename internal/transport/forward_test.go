package transport

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cvp2004/keyvee/api"
)

// fakeLeader answers the forwarding endpoints with fixed results.
type fakeLeader struct {
	index uint64
	err   error
}

func (f fakeLeader) ReadIndex(context.Context, *ReadIndexRequest) (*ReadIndexResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &ReadIndexResponse{Index: f.index}, nil
}

func (f fakeLeader) Put(context.Context, *api.PutRequest) (*api.PutResponse, error) {
	return &api.PutResponse{}, f.err
}

func (f fakeLeader) Delete(context.Context, *api.DeleteRequest) (*api.DeleteResponse, error) {
	return &api.DeleteResponse{}, f.err
}

func serveLeader(t *testing.T, l Leader) string {
	t.Helper()
	srv := httptest.NewServer(NewHandler(&fakeKV{}, nil, l))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func TestForwarderReturnsTheLeadersAnswer(t *testing.T) {
	f := NewForwarder()
	addr := serveLeader(t, fakeLeader{index: 42})
	resp, err := f.ReadIndex(t.Context(), addr)
	if err != nil || resp.Index != 42 {
		t.Fatalf("ReadIndex = %+v, %v; want 42", resp, err)
	}
	if _, err := f.Put(t.Context(), addr, &api.PutRequest{Key: "k"}); err != nil {
		t.Fatalf("Put: %v", err)
	}
}

func TestForwarderPassesOnTheLeadersError(t *testing.T) {
	f := NewForwarder()
	addr := serveLeader(t, fakeLeader{err: &api.Error{Code: api.CodeNotLeader, Message: "no", Leader: "elsewhere:1"}})
	_, err := f.Delete(t.Context(), addr, &api.DeleteRequest{Key: "k"})
	var apiErr *api.Error
	if !errors.As(err, &apiErr) || apiErr.Code != api.CodeNotLeader || apiErr.Leader != "elsewhere:1" {
		t.Fatalf("Delete error = %v, want NOT_LEADER naming elsewhere:1", err)
	}
}

func TestForwarderReportsAnUnreachableLeaderAsUnavailable(t *testing.T) {
	_, err := NewForwarder().ReadIndex(t.Context(), "127.0.0.1:1")
	var apiErr *api.Error
	if !errors.As(err, &apiErr) || apiErr.Code != api.CodeUnavailable {
		t.Fatalf("error = %v, want UNAVAILABLE", err)
	}
}
