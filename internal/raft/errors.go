package raft

import "errors"

// Errors returned by Node.
var (
	// ErrNotLeader means the node can't accept the request because it isn't
	// the leader. Status reports who is, if known.
	ErrNotLeader = errors.New("raft: not the leader")
	// ErrDropped means a proposal's log slot went to another leader's entry,
	// so the proposal was not applied.
	ErrDropped = errors.New("raft: proposal dropped by a leader change")
	// ErrStopped means the node shut down before the request finished.
	ErrStopped = errors.New("raft: node stopped")
)
