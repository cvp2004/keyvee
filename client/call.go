package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/cvp2004/keyvee/api"
)

// rpc is one request/response pair for api method.
type rpc struct {
	method string
	req    any
	resp   any // decoded from a 200 reply
}

// call sends r to the first endpoint.
func (c *Client) call(ctx context.Context, r rpc) error {
	err := c.post(ctx, c.endpoints[0], r)
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.Join(ErrTimeout, err)
	}
	return err
}

// post sends r to endpoint and decodes a 200 reply into r.resp. Other
// replies become errors (see decodeError).
func (c *Client) post(ctx context.Context, endpoint string, r rpc) error {
	body, err := json.Marshal(r.req)
	if err != nil {
		return fmt.Errorf("encode %s request: %w", r.method, err)
	}
	url := "http://" + endpoint + api.Path(r.method)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := c.http.Do(httpReq)
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(httpResp.Body).Decode(r.resp); err != nil {
			return fmt.Errorf("decode %s response: %w", r.method, err)
		}
		return nil
	}
	return decodeError(httpResp)
}

// decodeError turns a non-200 reply into an error wrapping the *api.Error
// and, where one fits, the matching Err* value.
func decodeError(r *http.Response) error {
	var body api.ErrorResponse
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Error == nil {
		return fmt.Errorf("unexpected HTTP %d from server", r.StatusCode)
	}
	apiErr := body.Error
	switch apiErr.Code {
	case api.CodeNotFound:
		return errors.Join(ErrNotFound, apiErr)
	case api.CodeInvalidArgument:
		return errors.Join(ErrInvalidArgument, apiErr)
	case api.CodeUnavailable, api.CodeNotLeader:
		return errors.Join(ErrUnavailable, apiErr)
	default:
		return apiErr
	}
}
