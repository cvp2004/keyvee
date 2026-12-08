package kv

import (
	"bytes"
	"errors"
	"testing"
)

func TestPutThenGetReturnsValue(t *testing.T) {
	s := New()
	s.Put("pikachu", []byte("electric"))

	got, err := s.Get("pikachu")
	if err != nil || string(got) != "electric" {
		t.Fatalf("Get = %q, %v; want %q, nil", got, err, "electric")
	}
}

func TestGetMissingKeyReturnsErrNotFound(t *testing.T) {
	if _, err := New().Get("missingno"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(missing) error = %v, want ErrNotFound", err)
	}
}

func TestDeleteRemovesKeyAndIsIdempotent(t *testing.T) {
	s := New()
	s.Put("k", []byte("v"))
	s.Delete("k")
	s.Delete("k")

	if _, err := s.Get("k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after Delete error = %v, want ErrNotFound", err)
	}
}

func TestEmptyValueIsStoredNotAbsent(t *testing.T) {
	s := New()
	s.Put("k", nil)

	got, err := s.Get("k")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("Get = %v, %v; want empty non-nil value", got, err)
	}
}

func TestStoreCopiesValuesInAndOut(t *testing.T) {
	s := New()
	in := []byte("abc")
	s.Put("k", in)
	in[0] = 'X'

	out, _ := s.Get("k")
	out[1] = 'Y'

	if got, _ := s.Get("k"); !bytes.Equal(got, []byte("abc")) {
		t.Fatalf("stored value = %q, want %q", got, "abc")
	}
}
