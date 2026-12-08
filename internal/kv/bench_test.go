package kv

import (
	"fmt"
	"testing"
)

func storeWith(n int) *Store {
	s := New()
	for i := range n {
		s.Put(fmt.Sprintf("key-%07d", i), []byte("a value of moderate size"))
	}
	return s
}

// BenchmarkSnapshotCapture measures what the applier waits for: cloning the
// tree and the sessions. It doesn't grow with the number of keys.
func BenchmarkSnapshotCapture(b *testing.B) {
	s := storeWith(100_000)
	for b.Loop() {
		s.Snapshot()
		s.Put("key-0000000", []byte("x")) // pay for the first copy-on-write
	}
}

// BenchmarkSnapshotEncode measures the encoding, which runs on its own
// goroutine. It grows with the number of keys.
func BenchmarkSnapshotEncode(b *testing.B) {
	encode := storeWith(100_000).Snapshot()
	for b.Loop() {
		if _, err := encode(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGet(b *testing.B) {
	s := storeWith(100_000)
	for b.Loop() {
		if _, err := s.Get("key-0050000"); err != nil {
			b.Fatal(err)
		}
	}
}
