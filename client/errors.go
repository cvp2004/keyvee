package client

import (
	"errors"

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

// A kindError tags cause with one of the Err* values, so errors.Is matches
// the kind while errors.As still reaches the cause, e.g. an *api.Error.
type kindError struct {
	kind  error
	cause error
}

// Error returns the cause's message, without the kind, so "key not found"
// isn't printed twice. An *api.Error shows its message without its code.
func (e *kindError) Error() string {
	var apiErr *api.Error
	if errors.As(e.cause, &apiErr) {
		return apiErr.Message
	}
	return e.cause.Error()
}

func (e *kindError) Unwrap() []error { return []error{e.kind, e.cause} }

// withKind returns cause tagged with kind.
func withKind(kind, cause error) error {
	return &kindError{kind: kind, cause: cause}
}
