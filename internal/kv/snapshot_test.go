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

func TestRestoreRejectsDamagedSnapshot(t *testing.T) {
	src := New()
	applyAll(t, src, put("a", "1", from{"c", 1, 1}), put("b", "2", from{}))
	snap, err := src.Snapshot()()
	if err != nil {
		t.Fatal(err)
	}
	for i := range snap {
		if err := New().Restore(snap[:i]); err == nil {
			t.Fatalf("Restore(first %d of %d bytes) succeeded, want error", i, len(snap))
		}
	}
	if err := New().Restore(append(snap, 0)); err == nil {
		t.Fatal("Restore(snapshot + trailing byte) succeeded, want error")
	}
	if err := New().Restore(append([]byte{9}, snap[1:]...)); err == nil {
		t.Fatal("Restore(unknown version) succeeded, want error")
	}
}

// Data directories written before the binary encoding hold JSON snapshots.
func TestRestoreReadsJSONSnapshot(t *testing.T) {
	s := New()
	err := s.Restore([]byte(`{"data":{"pet":"Y2F0","empty":""},"sessions":{"c":{"first_pending":1,"applied":{"2":{}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := value(t, s, "pet"); got != "cat" {
		t.Fatalf("pet = %q, want cat", got)
	}
	if got := value(t, s, "empty"); got != "" {
		t.Fatalf("empty = %q, want empty", got)
	}
	applyAll(t, s, put("pet", "dog", from{"c", 2, 1}))
	if got := value(t, s, "pet"); got != "cat" {
		t.Fatalf("a retry recorded in the JSON sessions was re-applied: pet = %q", got)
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
