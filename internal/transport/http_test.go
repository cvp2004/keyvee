package transport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cvp2004/keyvee/api"
)

// fakeKV stores values in a map and returns errors as a real server would.
type fakeKV struct{ data map[string][]byte }

func (f *fakeKV) Get(_ context.Context, req *api.GetRequest) (*api.GetResponse, error) {
	v, ok := f.data[req.Key]
	if !ok {
		return nil, api.Errorf(api.CodeNotFound, "no key %q", req.Key)
	}
	return &api.GetResponse{Value: v}, nil
}

func (f *fakeKV) Put(_ context.Context, req *api.PutRequest) (*api.PutResponse, error) {
	if req.Key == "boom" {
		return nil, errors.New("disk on fire")
	}
	f.data[req.Key] = req.Value
	return &api.PutResponse{}, nil
}

func (f *fakeKV) Delete(_ context.Context, req *api.DeleteRequest) (*api.DeleteResponse, error) {
	delete(f.data, req.Key)
	return &api.DeleteResponse{}, nil
}

// call is one HTTP request sent to the handler under test.
type call struct{ method, path, body string }

func send(t *testing.T, h http.Handler, c call) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), c.method, c.path, strings.NewReader(c.body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func TestHandlerServesKVMethods(t *testing.T) {
	h := NewHandler(&fakeKV{data: map[string][]byte{}}, nil, nil)

	if code, body := send(t, h, call{"POST", "/v1/Put", `{"key":"x","value":"NQ=="}`}); code != 200 || body != "{}" {
		t.Fatalf("Put = %d %s, want 200 {}", code, body)
	}
	if code, body := send(t, h, call{"POST", "/v1/Get", `{"key":"x"}`}); code != 200 || body != `{"value":"NQ=="}` {
		t.Fatalf("Get = %d %s, want 200 {\"value\":\"NQ==\"}", code, body)
	}
}

func TestHandlerErrors(t *testing.T) {
	h := NewHandler(&fakeKV{data: map[string][]byte{}}, nil, nil)
	tests := []struct {
		name       string
		req        call
		wantStatus int
		wantCode   api.Code
	}{
		{"missing key", call{"POST", "/v1/Get", `{"key":"nope"}`}, 404, api.CodeNotFound},
		{"malformed body", call{"POST", "/v1/Get", `{"key":`}, 400, api.CodeInvalidArgument},
		{"unknown field", call{"POST", "/v1/Get", `{"kee":"x"}`}, 400, api.CodeInvalidArgument},
		{"not POST", call{"GET", "/v1/Get", ``}, 405, api.CodeInvalidArgument},
		{"unknown method", call{"POST", "/v1/Frobnicate", `{}`}, 501, api.CodeUnimplemented},
		{"internal error hidden", call{"POST", "/v1/Put", `{"key":"boom"}`}, 500, api.CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, body := send(t, h, tt.req)
			var resp api.ErrorResponse
			if err := json.Unmarshal([]byte(body), &resp); err != nil || resp.Error == nil {
				t.Fatalf("body %q is not an error response: %v", body, err)
			}
			if code != tt.wantStatus || resp.Error.Code != tt.wantCode {
				t.Fatalf("got %d %s, want %d %s", code, resp.Error.Code, tt.wantStatus, tt.wantCode)
			}
			if strings.Contains(body, "fire") {
				t.Fatalf("internal error text leaked: %s", body)
			}
		})
	}
}

func (f *fakeKV) Status(context.Context, *api.StatusRequest) (*api.StatusResponse, error) {
	return &api.StatusResponse{ID: "n1", Role: "leader"}, nil
}
