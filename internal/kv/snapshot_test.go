package kv

import (
	"errors"
	"testing"
)

func TestSnapshotRestoreReplacesState(t *testing.T) {
	src := New()
	src.Put("a", []byte("1"))
	src.Put("empty", nil)
	snap, err := src.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	dst := New()
	dst.Put("stale", []byte("x"))
	if err := dst.Restore(snap); err != nil {
		t.Fatal(err)
	}
	if v, err := dst.Get("a"); err != nil || string(v) != "1" {
		t.Fatalf("Get(a) = %q, %v", v, err)
	}
	if v, err := dst.Get("empty"); err != nil || v == nil {
		t.Fatalf("Get(empty) = %v, %v; want empty, present", v, err)
	}
	if _, err := dst.Get("stale"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(stale) error = %v, want ErrNotFound", err)
	}
}
