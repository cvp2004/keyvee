package kv

import (
	"bytes"
	"errors"
	"sync"
)

// ErrNotFound is returned by Get when the key has no value.
var ErrNotFound = errors.New("key not found")

// Store is an in-memory, ordered key → bytes map. It is safe for concurrent
// use. The zero value is not usable; call New.
type Store struct {
	mu       sync.RWMutex
	data     *tree    // guarded by mu; copy-on-write, so Snapshot can clone it cheaply
	sessions sessions // guarded by mu: dedup state for Apply
}

// New returns an empty Store.
func New() *Store {
	return &Store{data: newTree(storeDegree), sessions: sessions{}}
}

// Get returns a copy of the value stored under key, or ErrNotFound.
func (s *Store) Get(key string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data.get(key)
	if !ok {
		return nil, ErrNotFound
	}
	return bytes.Clone(v), nil
}

// Put stores a copy of value under key, replacing any existing value.
func (s *Store) Put(key string, value []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.set(key, value)
}

// Delete removes key. Deleting a missing key does nothing.
func (s *Store) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.delete(key)
}

// set stores a copy of value. Caller must hold s.mu.
func (s *Store) set(key string, value []byte) {
	s.data.set(key, ownedCopy(value))
}

// ownedCopy returns a copy of value for the tree to keep. Clone keeps nil as
// nil; it returns an empty slice instead, so Get can tell "present but
// empty" from "absent".
func ownedCopy(value []byte) []byte {
	v := bytes.Clone(value)
	if v == nil {
		v = []byte{}
	}
	return v
}
