package raft

import (
	"context"
	"fmt"
)

// runApplier applies committed entries to the state machine, in order, until
// ctx is cancelled or the state machine fails. It is the only caller of the
// state machine, which also makes it the one place snapshots are taken.
func (n *Node) runApplier(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-n.applyNeeded:
		}
		n.mu.Lock()
		snap, entries := n.c.takeCommitted()
		n.mu.Unlock()

		if snap != nil {
			if err := n.restore(snap); err != nil {
				return err
			}
		}
		for _, e := range entries {
			if err := n.apply(e); err != nil {
				return err
			}
		}
		if err := n.maybeSnapshot(); err != nil {
			return err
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

// restore installs a snapshot received from the leader. Proposals it covers
// can't be matched to entries any more, so they resolve as ErrDropped.
func (n *Node) restore(snap *Snapshot) error {
	if err := n.sm.Restore(snap.Data); err != nil {
		return fmt.Errorf("restore snapshot at %d: %w", snap.LastIncludedIndex, err)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.applied = snap.LastIncludedIndex
	for i, p := range n.pending {
		if i <= snap.LastIncludedIndex {
			p.done <- ErrDropped
			delete(n.pending, i)
		}
	}
	n.notifyLocked()
	return nil
}

// maybeSnapshot compacts the log once it holds snapEvery applied entries.
// It runs between applies, so the snapshot matches n.applied exactly.
func (n *Node) maybeSnapshot() error {
	n.mu.Lock()
	applied, compacted := n.applied, n.c.log.entries[0].Index
	n.mu.Unlock()
	if applied-compacted < n.snapEvery {
		return nil
	}
	data, err := n.sm.Snapshot()
	if err != nil {
		return fmt.Errorf("snapshot at %d: %w", applied, err)
	}
	n.update(func(c *core) { c.compact(applied, data) })
	return nil
}
