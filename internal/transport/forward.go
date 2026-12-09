package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/cvp2004/keyvee/api"
)

// Paths a follower calls on the leader on a client's behalf. A node
// answering on these never forwards again, so a client request takes at
// most one extra hop.
const (
	ReadIndexPath     = "/raft/v1/ReadIndex"
	ForwardPutPath    = "/raft/v1/Put"
	ForwardDeletePath = "/raft/v1/Delete"
)

// forwardTimeout bounds one forwarded call when the caller's context has no
// earlier deadline.
const forwardTimeout = 5 * time.Second

// Leader is what a node serves to followers forwarding client requests.
// Each method answers only on the leader, with NOT_LEADER otherwise.
type Leader interface {
	// ReadIndex confirms leadership with a majority and returns an index
	// that, once applied, makes a read linearizable (raft.Node.ReadIndex).
	ReadIndex(ctx context.Context, req *ReadIndexRequest) (*ReadIndexResponse, error)
	Put(ctx context.Context, req *api.PutRequest) (*api.PutResponse, error)
	Delete(ctx context.Context, req *api.DeleteRequest) (*api.DeleteResponse, error)
}

// ReadIndexRequest is the body of POST ReadIndexPath. Empty.
type ReadIndexRequest struct{}

// ReadIndexResponse is the success body of POST ReadIndexPath.
type ReadIndexResponse struct {
	Index uint64 `json:"index"`
}

// Forwarder calls a leader's forwarding endpoints. It is safe for
// concurrent use.
type Forwarder struct {
	http *http.Client
}

// NewForwarder returns a Forwarder.
func NewForwarder() *Forwarder {
	return &Forwarder{http: &http.Client{Timeout: forwardTimeout}}
}

// ReadIndex asks the leader at addr for a read index.
func (f *Forwarder) ReadIndex(ctx context.Context, addr string) (*ReadIndexResponse, error) {
	resp := new(ReadIndexResponse)
	return resp, f.post(ctx, addr, forwardCall{ReadIndexPath, &ReadIndexRequest{}, resp})
}

// Put forwards req to the leader at addr.
func (f *Forwarder) Put(ctx context.Context, addr string, req *api.PutRequest) (*api.PutResponse, error) {
	resp := new(api.PutResponse)
	return resp, f.post(ctx, addr, forwardCall{ForwardPutPath, req, resp})
}

// Delete forwards req to the leader at addr.
func (f *Forwarder) Delete(ctx context.Context, addr string, req *api.DeleteRequest) (*api.DeleteResponse, error) {
	resp := new(api.DeleteResponse)
	return resp, f.post(ctx, addr, forwardCall{ForwardDeletePath, req, resp})
}

// forwardCall is one forwarded request: where it goes, its body, and where to
// decode a successful reply.
type forwardCall struct {
	path string
	req  any
	resp any
}

// post sends c to addr. The error is always an *api.Error: the leader's
// own error, or UNAVAILABLE if it couldn't be reached.
func (f *Forwarder) post(ctx context.Context, addr string, c forwardCall) error {
	body, err := json.Marshal(c.req)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+c.path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.http.Do(req)
	if err != nil {
		return api.Errorf(api.CodeUnavailable, "leader %s unreachable: %v", addr, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(c.resp); err != nil {
			return api.Errorf(api.CodeUnavailable, "bad reply from leader %s: %v", addr, err)
		}
		return nil
	}
	var e api.ErrorResponse
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil || e.Error == nil {
		return api.Errorf(api.CodeUnavailable, "leader %s: HTTP %d", addr, resp.StatusCode)
	}
	return e.Error
}
