package raft

import (
	"slices"
	"sync"
)

// memStorage is an in-memory Storage. Like a disk, it keeps its contents
// when the node using it "crashes" and a new one is built on top of it.
type memStorage struct {
	mu        sync.Mutex
	records   [][]byte // guarded by mu
	snapshot  []byte   // guarded by mu
	appendErr error    // guarded by mu: if set, Append fails with it
}

func (m *memStorage) Append(records [][]byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.appendErr != nil {
		return m.appendErr
	}
	for _, r := range records {
		m.records = append(m.records, slices.Clone(r))
	}
	return nil
}

func (m *memStorage) Records() ([][]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.records), nil
}

func (m *memStorage) failAppends(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.appendErr = err
}

func (m *memStorage) Rewrite(records [][]byte) error {
	m.mu.Lock()
	m.records = nil
	m.mu.Unlock()
	return m.Append(records)
}

func (m *memStorage) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.snapshot), nil
}

func (m *memStorage) SaveSnapshot(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.snapshot = slices.Clone(data)
	return nil
}
