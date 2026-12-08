package kv

import (
	"encoding/json"
	"fmt"
)

// Snapshot returns the store's whole state, encoded for Restore.
func (s *Store) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return json.Marshal(s.data)
}

// Restore replaces the store's state with a Snapshot.
func (s *Store) Restore(snapshot []byte) error {
	data := map[string][]byte{}
	if err := json.Unmarshal(snapshot, &data); err != nil {
		return fmt.Errorf("restore kv snapshot: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = data
	return nil
}
