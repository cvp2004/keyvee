package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cvp2004/keyvee/api"
)

// fakeServer answers the RPCs with an in-memory map, like a real node.
func fakeServer(t *testing.T) *Client {
	t.Helper()
	data := map[string][]byte{}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/Put", func(w http.ResponseWriter, r *http.Request) {
		var req api.PutRequest
		decodeBody(t, r, &req)
		data[req.Key] = req.Value
		_, _ = w.Write([]byte("{}"))
	})
	mux.HandleFunc("/v1/Get", func(w http.ResponseWriter, r *http.Request) {
		var req api.GetRequest
		decodeBody(t, r, &req)
		v, ok := data[req.Key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"no"}}`))
			return
		}
		writeJSON(t, w, api.GetResponse{Value: v})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	c, err := New([]string{strings.TrimPrefix(srv.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPutThenGet(t *testing.T) {
	c, ctx := fakeServer(t), t.Context()
	if err := c.Put(ctx, "x", []byte("5")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := c.Get(ctx, "x")
	if err != nil || string(got) != "5" {
		t.Fatalf("Get = %q, %v; want 5", got, err)
	}
}

func TestGetMissingKeyReturnsErrNotFound(t *testing.T) {
	if _, err := fakeServer(t).Get(t.Context(), "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get error = %v, want ErrNotFound", err)
	}
}

func TestInvalidKeyFailsWithoutCallingServer(t *testing.T) {
	c, err := New([]string{"unused:1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(context.Background(), ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("Delete(\"\") error = %v, want ErrInvalidArgument", err)
	}
}

func TestErrorKeepsKindAndAPIErrorWithoutDuplicateText(t *testing.T) {
	_, err := fakeServer(t).Get(t.Context(), "nope")
	var apiErr *api.Error
	if !errors.As(err, &apiErr) || apiErr.Code != api.CodeNotFound {
		t.Fatalf("errors.As(*api.Error) failed for %v", err)
	}
	if got := err.Error(); got != "no" {
		t.Fatalf("Error() = %q, want the server message %q", got, "no")
	}
}
