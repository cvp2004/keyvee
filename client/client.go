package client

import (
	"context"
	"errors"
	"net/http"
)

// Errors returned by Client methods. Check for them with errors.Is:
//
//	if errors.Is(err, client.ErrNotFound) { ... }
var (
	ErrNotFound        = errors.New("key not found")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrUnavailable     = errors.New("cluster unavailable")
	ErrTimeout         = errors.New("request timed out")
)

// errNotImplemented is returned by the stubs below until they are written.
var errNotImplemented = errors.New("client: not implemented yet")

// Client talks to a keyvee cluster. It is safe for concurrent use.
type Client struct {
	endpoints []string // server addresses, e.g. "localhost:7001"
	http      *http.Client
}

// New returns a Client for the cluster at the given server addresses.
func New(endpoints []string) (*Client, error) {
	if len(endpoints) == 0 {
		return nil, errors.New("client: at least one endpoint is required")
	}
	return &Client{
		endpoints: endpoints,
		http:      &http.Client{},
	}, nil
}

// Get returns the value stored under key, or ErrNotFound if there is none.
func (c *Client) Get(ctx context.Context, key string) ([]byte, error) {
	// TODO(egg): validate the key (api.ValidateKey), POST api.GetRequest to
	// api.Path(api.MethodGet), decode api.GetResponse, and map api error
	// codes to the Err* values above.
	return nil, errNotImplemented
}

// Put stores value under key, replacing any existing value.
func (c *Client) Put(ctx context.Context, key string, value []byte) error {
	// TODO(egg): same pattern as Get, with api.PutRequest / api.PutResponse.
	return errNotImplemented
}

// Delete removes key. Deleting a key that doesn't exist is not an error.
func (c *Client) Delete(ctx context.Context, key string) error {
	// TODO(egg): same pattern as Get, with api.DeleteRequest / api.DeleteResponse.
	return errNotImplemented
}
