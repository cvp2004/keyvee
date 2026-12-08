package client

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/cvp2004/keyvee/api"
)

// Client talks to a keyvee cluster. It finds the leader itself, retries on
// other nodes when one fails, and is safe for concurrent use.
type Client struct {
	endpoints []string // server addresses, e.g. "localhost:7001"
	http      *http.Client

	id string // random session ID for exactly-once writes

	mu      sync.Mutex
	leader  string              // guarded by mu: last known leader address, or ""
	next    int                 // guarded by mu: round-robin position in endpoints
	lastSeq uint64              // guarded by mu: Seq of the newest write
	pending map[uint64]struct{} // guarded by mu: Seqs of writes awaiting an answer
}

// New returns a Client for the cluster at the given server addresses.
func New(endpoints []string) (*Client, error) {
	if len(endpoints) == 0 {
		return nil, errors.New("client: at least one endpoint is required")
	}
	return &Client{
		endpoints: endpoints,
		http:      &http.Client{},
		id:        newClientID(),
		pending:   map[uint64]struct{}{},
	}, nil
}

// Get returns the value stored under key, or ErrNotFound if there is none.
func (c *Client) Get(ctx context.Context, key string) ([]byte, error) {
	if err := validate(api.ValidateKey(key)); err != nil {
		return nil, err
	}
	var resp api.GetResponse
	if err := c.call(ctx, rpc{api.MethodGet, &api.GetRequest{Key: key}, &resp}); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// Put stores value under key, replacing any existing value. It takes effect
// exactly once, even if the client retries it.
func (c *Client) Put(ctx context.Context, key string, value []byte) error {
	if err := validate(api.ValidateKey(key), api.ValidateValue(value)); err != nil {
		return err
	}
	s := c.begin()
	defer c.finish(s)
	return c.call(ctx, rpc{api.MethodPut, &api.PutRequest{Key: key, Value: value, Session: s}, &api.PutResponse{}})
}

// Delete removes key. Deleting a key that doesn't exist is not an error.
// It takes effect exactly once, even if the client retries it.
func (c *Client) Delete(ctx context.Context, key string) error {
	if err := validate(api.ValidateKey(key)); err != nil {
		return err
	}
	s := c.begin()
	defer c.finish(s)
	return c.call(ctx, rpc{api.MethodDelete, &api.DeleteRequest{Key: key, Session: s}, &api.DeleteResponse{}})
}

// validate returns the first non-nil error, wrapped as ErrInvalidArgument.
func validate(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return withKind(ErrInvalidArgument, err)
		}
	}
	return nil
}
