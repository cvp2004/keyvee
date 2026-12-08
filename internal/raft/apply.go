package raft

import (
	"context"
	"fmt"
)

// runApplier applies committed entries to the state machine, in order, until
// ctx is cancelled or the state machine fails. It is the only caller of the
// state machine, which also makes it the one place snapshots are taken.
// A snapshot is encoded on its own goroutine while applying continues;
// runApplier compacts the log when it is done, and waits for it on return.
func (n *Node) runApplier(ctx context.Context) error {
	var encoding <-chan encodedSnapshot // nil unless a snapshot is being encoded
	defer func() {
		if encoding != nil {
			<-encoding
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case s := <-encoding:
			encoding = nil
			if s.err != nil {
				return s.err
			}
			n.update(func(c *core) { c.compact(s.index, s.data) })
		case <-n.applyNeeded:
			if err := n.applyCommitted(); err != nil {
				return err
			}
		}
		if encoding == nil {
			encoding = n.maybeSnapshot()
		}
	}
}

// applyCommitted applies every committed entry not yet applied, after first
// installing a snapshot from the leader if one arrived.
func (n *Node) applyCommitted() error {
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
	return nil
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

// encodedSnapshot is the result of encoding a snapshot taken at index.
type encodedSnapshot struct {
	index uint64
	data  []byte
	err   error
}

// maybeSnapshot starts a snapshot once the log holds snapEvery applied
// entries, and returns a channel that gets the encoded result; or nil if no
// snapshot is due. It captures the state between applies, so the snapshot
// matches n.applied exactly, then encodes it on a new goroutine.
func (n *Node) maybeSnapshot() <-chan encodedSnapshot {
	n.mu.Lock()
	applied, compacted := n.applied, n.c.log.entries[0].Index
	n.mu.Unlock()
	if applied-compacted < n.snapEvery {
		return nil
	}
	encode := n.sm.Snapshot()
	done := make(chan encodedSnapshot, 1)
	go func() {
		data, err := encode()
		if err != nil {
			err = fmt.Errorf("snapshot at %d: %w", applied, err)
		}
		done <- encodedSnapshot{index: applied, data: data, err: err}
	}()
	return done
}
