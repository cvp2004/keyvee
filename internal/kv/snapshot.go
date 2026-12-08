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

// Snapshot returns the store's whole state, encoded for Restore.
func (s *Store) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return json.Marshal(snapshot{Data: s.data, Sessions: s.sessions})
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data, s.sessions = snap.Data, snap.Sessions
	return nil
}
