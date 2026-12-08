package api

import (
	"context"
	"unicode/utf8"
)

// PathPrefix is the URL prefix every RPC is served under.
const PathPrefix = "/v1/"

// RPC method names. Each one is served at PathPrefix + name, e.g. "/v1/Get".
const (
	MethodGet    = "Get"
	MethodPut    = "Put"
	MethodDelete = "Delete"
	MethodStatus = "Status"
)

// Path returns the HTTP path for an RPC method: Path(MethodGet) == "/v1/Get".
func Path(method string) string { return PathPrefix + method }

// Size limits for keys and values.
const (
	MaxKeyLen   = 1 << 10 // 1 KiB
	MaxValueLen = 1 << 20 // 1 MiB
)

// KV is the key-value service a keyvee server offers. Package internal/server
// implements it; internal/transport serves each method at Path(method).
// Methods take request/response structs so fields can be added compatibly.
type KV interface {
	Get(ctx context.Context, req *GetRequest) (*GetResponse, error)
	Put(ctx context.Context, req *PutRequest) (*PutResponse, error)
	Delete(ctx context.Context, req *DeleteRequest) (*DeleteResponse, error)
	// Status reports the answering node's own view of the cluster. Any
	// node answers it; it is for operators, not for reading data.
	Status(ctx context.Context, req *StatusRequest) (*StatusResponse, error)
}

// GetRequest is the body of POST /v1/Get.
type GetRequest struct {
	Key string `json:"key"`
}

// GetResponse is the success body of POST /v1/Get.
// Value is base64-encoded in JSON (encoding/json does this for []byte).
type GetResponse struct {
	Value []byte `json:"value"`
}

// Session identifies a write for exactly-once application across retries
// (docs/api.md §2.1). Its fields are optional; with no ClientID the write is
// applied every time it is received.
type Session struct {
	ClientID string `json:"client_id,omitempty"`
	// Seq numbers the client's writes from 1. A retry reuses its Seq.
	Seq uint64 `json:"seq,omitempty"`
	// FirstPending is the lowest Seq the client is still waiting on, so the
	// server may forget every Seq below it.
	FirstPending uint64 `json:"first_pending,omitempty"`
}

// PutRequest is the body of POST /v1/Put.
type PutRequest struct {
	Key   string `json:"key"`
	Value []byte `json:"value"`
	Session
}

// PutResponse is the success body of POST /v1/Put. Empty for now.
type PutResponse struct{}

// DeleteRequest is the body of POST /v1/Delete.
type DeleteRequest struct {
	Key string `json:"key"`
	Session
}

// DeleteResponse is the success body of POST /v1/Delete. Empty for now.
type DeleteResponse struct{}

// ValidateKey reports whether key is acceptable: non-empty, valid UTF-8,
// and at most MaxKeyLen bytes. It returns an INVALID_ARGUMENT *Error if not.
func ValidateKey(key string) error {
	switch {
	case key == "":
		return Errorf(CodeInvalidArgument, "key must not be empty")
	case len(key) > MaxKeyLen:
		return Errorf(CodeInvalidArgument, "key is %d bytes; max is %d", len(key), MaxKeyLen)
	case !utf8.ValidString(key):
		return Errorf(CodeInvalidArgument, "key is not valid UTF-8")
	}
	return nil
}

// ValidateValue reports whether value is at most MaxValueLen bytes.
// It returns an INVALID_ARGUMENT *Error if not.
func ValidateValue(value []byte) error {
	if len(value) > MaxValueLen {
		return Errorf(CodeInvalidArgument, "value is %d bytes; max is %d", len(value), MaxValueLen)
	}
	return nil
}

// MaxClientIDLen limits Session.ClientID.
const MaxClientIDLen = 64

// ValidateSession reports whether s is acceptable: empty, or a ClientID of
// at most MaxClientIDLen bytes with Seq >= 1 and FirstPending <= Seq. It
// returns an INVALID_ARGUMENT *Error if not.
func ValidateSession(s Session) error {
	switch {
	case s.ClientID == "" && s.Seq == 0 && s.FirstPending == 0:
		return nil
	case s.ClientID == "" || len(s.ClientID) > MaxClientIDLen:
		return Errorf(CodeInvalidArgument, "client_id must be 1 to %d bytes", MaxClientIDLen)
	case s.Seq == 0:
		return Errorf(CodeInvalidArgument, "seq must be at least 1")
	case s.FirstPending > s.Seq:
		return Errorf(CodeInvalidArgument, "first_pending %d is above seq %d", s.FirstPending, s.Seq)
	}
	return nil
}

// StatusRequest is the body of POST /v1/Status. Empty for now.
type StatusRequest struct{}

// StatusResponse is the success body of POST /v1/Status: one node's view.
type StatusResponse struct {
	ID           string `json:"id"`
	Role         string `json:"role"` // "leader", "follower" or "candidate"
	Term         uint64 `json:"term"`
	Leader       string `json:"leader,omitempty"` // leader's address, if known
	CommitIndex  uint64 `json:"commit_index"`
	AppliedIndex uint64 `json:"applied_index"`
	LastIndex    uint64 `json:"last_index"`
}
