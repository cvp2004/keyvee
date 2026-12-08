package kv

import (
	"errors"
	"testing"
)

func TestCommandsRoundTripAndApply(t *testing.T) {
	s := New()
	for _, c := range []Command{
		{Op: OpPut, Key: "a", Value: []byte("1")},
		{Op: OpPut, Key: "b", Value: []byte("2")},
		{Op: OpDelete, Key: "a"},
	} {
		data, err := c.Encode()
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeCommand(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Apply(decoded); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Get("a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(a) error = %v, want ErrNotFound", err)
	}
	if v, err := s.Get("b"); err != nil || string(v) != "2" {
		t.Fatalf("Get(b) = %q, %v; want 2", v, err)
	}
}

func TestApplyRejectsUnknownOp(t *testing.T) {
	if err := New().Apply(Command{Op: "explode"}); err == nil {
		t.Fatal("Apply(unknown op) succeeded, want error")
	}
}
