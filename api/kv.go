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

// PutRequest is the body of POST /v1/Put.
type PutRequest struct {
	Key   string `json:"key"`
	Value []byte `json:"value"`
}

// PutResponse is the success body of POST /v1/Put. Empty for now.
type PutResponse struct{}

// DeleteRequest is the body of POST /v1/Delete.
type DeleteRequest struct {
	Key string `json:"key"`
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
