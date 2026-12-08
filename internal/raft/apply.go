package raft

import (
	"context"
	"fmt"
)

// runApplier applies committed entries to the state machine, in order, until
// ctx is cancelled or Apply fails. It is the only caller of the state machine.
func (n *Node) runApplier(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-n.applyNeeded:
		}
		n.mu.Lock()
		entries := n.c.takeCommitted()
		n.mu.Unlock()

		for _, e := range entries {
			if err := n.apply(e); err != nil {
				return err
			}
		}
	}
}

// apply applies one entry, then resolves the proposal waiting on its index.
func (n *Node) apply(e Entry) error {
	if len(e.Data) > 0 {
		if err := n.sm.Apply(e); err != nil {
			return fmt.Errorf("apply entry %d: %w", e.Index, err)
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.applied = e.Index
	if p, ok := n.pending[e.Index]; ok {
		// The slot holds our entry only if the term matches (Log Matching, §5.3).
		if p.term == e.Term {
			p.done <- nil
		} else {
			p.done <- ErrDropped
		}
		delete(n.pending, e.Index)
	}
	n.notifyLocked()
	return nil
}
