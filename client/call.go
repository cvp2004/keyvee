package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/cvp2004/keyvee/api"
)

// Retry timing. A per-attempt timeout stops one stalled node (e.g. a leader cut off
// from the majority) from using up the caller's whole deadline.
const (
	attemptTimeout = time.Second
	minBackoff     = 20 * time.Millisecond
	maxBackoff     = time.Second
)

// rpc is one request/response pair for api method.
type rpc struct {
	method string
	req    any
	resp   any // decoded from a 200 reply
}

// call sends r to the cluster until it gets a definite answer or ctx ends.
// It follows NOT_LEADER hints straight away and backs off when no node can
// serve (no leader, node down).
func (c *Client) call(ctx context.Context, r rpc) error {
	backoff := minBackoff
	for {
		addr := c.target()
		attempt, cancel := context.WithTimeout(ctx, attemptTimeout)
		err := c.post(attempt, addr, r)
		cancel()
		if !errors.Is(err, ErrUnavailable) {
			return err
		}
		if hint := leaderHint(err); hint != "" && hint != addr {
			c.setLeader(hint)
			continue
		}
		c.forgetLeader(addr)
		if waitErr := sleep(ctx, backoff); waitErr != nil {
			return withKind(ErrTimeout, fmt.Errorf("%w (last error: %w)", waitErr, err))
		}
		backoff = min(2*backoff, maxBackoff)
	}
}

// sleep waits for d or until ctx ends, whichever is first.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// leaderHint returns the leader address carried by a NOT_LEADER error.
func leaderHint(err error) string {
	var apiErr *api.Error
	if errors.As(err, &apiErr) && apiErr.Code == api.CodeNotLeader {
		return apiErr.Leader
	}
	return ""
}

// post sends r to endpoint and decodes a 200 reply into r.resp. Other
// replies become errors (see decodeError). A failed connection or timeout
// is ErrUnavailable: another node may answer.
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
		return withKind(ErrUnavailable, err)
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
		return withKind(ErrNotFound, apiErr)
	case api.CodeInvalidArgument:
		return withKind(ErrInvalidArgument, apiErr)
	case api.CodeUnavailable, api.CodeNotLeader:
		return withKind(ErrUnavailable, apiErr)
	default:
		return apiErr
	}
}
