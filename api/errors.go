package api

import (
	"fmt"
	"net/http"
)

// Code is a machine-readable error category, sent as the "code" field of an
// error response.
type Code string

// Error codes. See docs/api.md for when each one is used.
const (
	CodeInvalidArgument Code = "INVALID_ARGUMENT"
	CodeNotFound        Code = "NOT_FOUND"
	CodeNotLeader       Code = "NOT_LEADER"
	CodeUnavailable     Code = "UNAVAILABLE"
	CodeInternal        Code = "INTERNAL"
	CodeUnimplemented   Code = "UNIMPLEMENTED"
)

// HTTPStatus returns the HTTP status code sent with c.
// Unknown codes map to 500.
func (c Code) HTTPStatus() int {
	switch c {
	case CodeInvalidArgument:
		return http.StatusBadRequest
	case CodeNotFound:
		return http.StatusNotFound
	case CodeNotLeader:
		return http.StatusMisdirectedRequest
	case CodeUnavailable:
		return http.StatusServiceUnavailable
	case CodeUnimplemented:
		return http.StatusNotImplemented
	default:
		return http.StatusInternalServerError
	}
}

// Error is an API error. It is both a Go error (it has an Error method) and
// the JSON object inside an error response.
type Error struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
	// Leader is the address of the current leader. Set only with
	// CodeNotLeader, and only when the node knows the leader.
	Leader string `json:"leader,omitempty"`
}

// Error implements the error interface.
func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Errorf builds an *Error with a formatted message.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrorResponse is the JSON body of every error response:
//
//	{"error": {"code": "NOT_FOUND", "message": "..."}}
type ErrorResponse struct {
	Error *Error `json:"error"`
}
