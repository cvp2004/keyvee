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

func TestCommandEncodingKeepsEveryField(t *testing.T) {
	for _, c := range []Command{
		{Op: OpPut, Key: "k", Value: []byte("v"), ClientID: "client-1", Seq: 300, FirstPending: 1 << 40},
		{Op: OpPut, Key: "", Value: []byte{}},
		{Op: OpDelete, Key: "gone"},
	} {
		data, err := c.Encode()
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeCommand(data)
		if err != nil {
			t.Fatal(err)
		}
		if got.Op != c.Op || got.Key != c.Key || string(got.Value) != string(c.Value) ||
			got.ClientID != c.ClientID || got.Seq != c.Seq || got.FirstPending != c.FirstPending {
			t.Fatalf("round trip of %+v = %+v", c, got)
		}
	}
}

func TestDecodeCommandRejectsDamagedBytes(t *testing.T) {
	data, err := Command{Op: OpPut, Key: "k", Value: []byte("v"), ClientID: "c", Seq: 1, FirstPending: 1}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	for i := range data {
		if _, err := DecodeCommand(data[:i]); err == nil {
			t.Fatalf("DecodeCommand(first %d of %d bytes) succeeded, want error", i, len(data))
		}
	}
	bad := map[string][]byte{
		"trailing byte":   append(append([]byte{}, data...), 0),
		"unknown version": append([]byte{9}, data[1:]...),
		"unknown op":      append([]byte{commandVersion, 9}, data[2:]...),
	}
	for name, b := range bad {
		if _, err := DecodeCommand(b); err == nil {
			t.Errorf("%s: DecodeCommand succeeded, want error", name)
		}
	}
}

func TestEncodeRejectsUnknownOp(t *testing.T) {
	if _, err := (Command{Op: "explode"}).Encode(); err == nil {
		t.Fatal("Encode(unknown op) succeeded, want error")
	}
}

// Logs written before the binary encoding hold JSON commands.
func TestDecodeCommandReadsJSON(t *testing.T) {
	c, err := DecodeCommand([]byte(`{"op":"put","key":"pet","value":"Y2F0","client_id":"c","seq":2,"first_pending":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Op != OpPut || c.Key != "pet" || string(c.Value) != "cat" || c.ClientID != "c" || c.Seq != 2 || c.FirstPending != 1 {
		t.Fatalf("DecodeCommand(JSON) = %+v", c)
	}
}

func TestApplyRejectsUnknownOp(t *testing.T) {
	if err := New().Apply(Command{Op: "explode"}); err == nil {
		t.Fatal("Apply(unknown op) succeeded, want error")
	}
}
