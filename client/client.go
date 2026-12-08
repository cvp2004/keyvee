package client

import (
	"context"
	"errors"
	"net/http"

	"github.com/cvp2004/keyvee/api"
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
	if err := validate(api.ValidateKey(key)); err != nil {
		return nil, err
	}
	var resp api.GetResponse
	if err := c.call(ctx, rpc{api.MethodGet, &api.GetRequest{Key: key}, &resp}); err != nil {
		return nil, err
	}
	return resp.Value, nil
}

// Put stores value under key, replacing any existing value.
func (c *Client) Put(ctx context.Context, key string, value []byte) error {
	if err := validate(api.ValidateKey(key), api.ValidateValue(value)); err != nil {
		return err
	}
	return c.call(ctx, rpc{api.MethodPut, &api.PutRequest{Key: key, Value: value}, &api.PutResponse{}})
}

// Delete removes key. Deleting a key that doesn't exist is not an error.
func (c *Client) Delete(ctx context.Context, key string) error {
	if err := validate(api.ValidateKey(key)); err != nil {
		return err
	}
	return c.call(ctx, rpc{api.MethodDelete, &api.DeleteRequest{Key: key}, &api.DeleteResponse{}})
}

// validate returns the first non-nil error, wrapped as ErrInvalidArgument.
func validate(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return errors.Join(ErrInvalidArgument, err)
		}
	}
	return nil
}
