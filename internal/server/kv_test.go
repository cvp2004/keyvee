package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/cvp2004/keyvee/api"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := New(Config{Addr: "localhost:0"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPutGetDelete(t *testing.T) {
	s, ctx := newTestServer(t), t.Context()

	if _, err := s.Put(ctx, &api.PutRequest{Key: "x", Value: []byte("5")}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := s.Get(ctx, &api.GetRequest{Key: "x"})
	if err != nil || string(got.Value) != "5" {
		t.Fatalf("Get = %v, %v; want 5", got, err)
	}
	if _, err := s.Delete(ctx, &api.DeleteRequest{Key: "x"}); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err = s.Get(ctx, &api.GetRequest{Key: "x"})
	if code := codeOf(err); code != api.CodeNotFound {
		t.Fatalf("Get after Delete code = %q, want NOT_FOUND", code)
	}
}

func TestInvalidRequestsReturnInvalidArgument(t *testing.T) {
	s, ctx := newTestServer(t), t.Context()
	_, errEmpty := s.Get(ctx, &api.GetRequest{Key: ""})
	_, errLong := s.Delete(ctx, &api.DeleteRequest{Key: strings.Repeat("k", api.MaxKeyLen+1)})
	_, errBig := s.Put(ctx, &api.PutRequest{Key: "k", Value: make([]byte, api.MaxValueLen+1)})

	for _, err := range []error{errEmpty, errLong, errBig} {
		if code := codeOf(err); code != api.CodeInvalidArgument {
			t.Errorf("code = %q, want INVALID_ARGUMENT (err %v)", code, err)
		}
	}
}

func codeOf(err error) api.Code {
	var apiErr *api.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return ""
}
