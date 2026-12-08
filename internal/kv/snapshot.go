package kv

import (
	"encoding/json"
	"fmt"
)

// snapshot is the encoded form of a Store. Sessions are part of the state:
// without them a node restored from a snapshot would re-apply retries.
type snapshot struct {
	Data     map[string][]byte `json:"data"`
	Sessions sessions          `json:"sessions"`
}

// Snapshot captures the store's whole state and returns a function that
// encodes it for Restore. Capturing is cheap: the data tree is cloned in
// O(1), copy-on-write, and only the small session table is copied. The
// returned function may run on another goroutine while the store keeps
// changing; it always encodes the state as it was when Snapshot returned.
func (s *Store) Snapshot() func() ([]byte, error) {
	s.mu.Lock() // clone gives the live tree a new owner, so it needs the write lock
	data, sess := s.data.clone(), s.sessions.clone()
	s.mu.Unlock()
	return func() ([]byte, error) {
		snap := snapshot{Data: make(map[string][]byte, data.len()), Sessions: sess}
		data.ascend(func(k string, v []byte) { snap.Data[k] = v })
		return json.Marshal(snap)
	}
}

// Restore replaces the store's state with a Snapshot.
func (s *Store) Restore(data []byte) error {
	snap := snapshot{Data: map[string][]byte{}, Sessions: sessions{}}
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("restore kv snapshot: %w", err)
	}
	for _, sess := range snap.Sessions {
		if sess.Applied == nil {
			sess.Applied = map[uint64]struct{}{}
		}
	}
	t := newTree(storeDegree)
	for k, v := range snap.Data {
		t.set(k, v)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data, s.sessions = t, snap.Sessions
	return nil
}
