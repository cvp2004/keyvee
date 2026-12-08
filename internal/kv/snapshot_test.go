package kv

import (
	"errors"
	"fmt"
	"testing"
)

func TestSnapshotRestoreReplacesState(t *testing.T) {
	src := New()
	src.Put("a", []byte("1"))
	src.Put("empty", nil)
	snap, err := src.Snapshot()()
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

// A snapshot encodes the state as it was when Snapshot returned, even while
// writes keep landing during the encode.
func TestSnapshotIsUnaffectedByLaterWrites(t *testing.T) {
	src := New()
	for i := range 1000 {
		src.Put(fmt.Sprint(i), []byte("before"))
	}
	encode := src.Snapshot()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 1000 {
			src.Put(fmt.Sprint(i), []byte("after"))
			src.Delete(fmt.Sprint(i + 500))
		}
	}()
	snap, err := encode()
	<-done
	if err != nil {
		t.Fatal(err)
	}

	dst := New()
	if err := dst.Restore(snap); err != nil {
		t.Fatal(err)
	}
	for i := range 1000 {
		if v, err := dst.Get(fmt.Sprint(i)); err != nil || string(v) != "before" {
			t.Fatalf("Get(%d) = %q, %v; want the value from before the snapshot", i, v, err)
		}
	}
}
