package transport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/cvp2004/keyvee/api"
)

// maxRequestBytes bounds a request body: a key with every byte JSON-escaped
// (\u00XX), a base64 value, and room for field names.
const maxRequestBytes = api.MaxKeyLen*6 + (api.MaxValueLen/3+1)*4 + 1<<10

// NewHandler returns an http.Handler that serves every api.KV method at
// api.Path(method), as specified in docs/api.md §2. If node is not nil, it
// also takes Raft messages from peers at PeerPath and SnapshotPath; if
// leader is not nil, it serves the forwarding endpoints (ReadIndexPath and
// the others).
func NewHandler(svc api.KV, node Stepper, leader Leader) http.Handler {
	mux := http.NewServeMux()
	if node != nil {
		mux.Handle(PeerPath, peerHandler(node))
		mux.Handle(SnapshotPath, snapshotHandler(node))
	}
	if leader != nil {
		mux.Handle(ReadIndexPath, rpc(leader.ReadIndex))
		mux.Handle(ForwardPutPath, rpc(leader.Put))
		mux.Handle(ForwardDeletePath, rpc(leader.Delete))
	}
	mux.Handle(api.Path(api.MethodGet), rpc(svc.Get))
	mux.Handle(api.Path(api.MethodPut), rpc(svc.Put))
	mux.Handle(api.Path(api.MethodDelete), rpc(svc.Delete))
	mux.Handle(api.Path(api.MethodStatus), rpc(svc.Status))
	mux.HandleFunc(api.PathPrefix, func(w http.ResponseWriter, r *http.Request) {
		writeError(w, api.Errorf(api.CodeUnimplemented, "unknown method %q", r.URL.Path))
	})
	return mux
}

// rpc adapts one api.KV method to an http.Handler: decode the request,
// call the method, encode the response or the error.
func rpc[Req, Resp any](call func(context.Context, *Req) (*Resp, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeJSON(w, http.StatusMethodNotAllowed, api.ErrorResponse{
				Error: api.Errorf(api.CodeInvalidArgument, "method %s not allowed; use POST", r.Method),
			})
			return
		}
		req := new(Req)
		if err := decode(w, r, req); err != nil {
			writeError(w, err)
			return
		}
		resp, err := call(r.Context(), req)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
}

// decode reads a JSON body of at most maxRequestBytes into v.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return api.Errorf(api.CodeInvalidArgument, "malformed request body: %v", err)
	}
	return nil
}

// writeError sends err as an error response. Errors that are not *api.Error
// become INTERNAL, without their text, so internal details don't leak.
func writeError(w http.ResponseWriter, err error) {
	var apiErr *api.Error
	if !errors.As(err, &apiErr) {
		apiErr = api.Errorf(api.CodeInternal, "internal error")
	}
	writeJSON(w, apiErr.Code.HTTPStatus(), api.ErrorResponse{Error: apiErr})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status is already sent; a failed write means the client went away.
	_ = json.NewEncoder(w).Encode(v)
}
