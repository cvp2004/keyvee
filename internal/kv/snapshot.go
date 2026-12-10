package kv

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// snapshotVersion is the first byte of an encoded snapshot. Older snapshots
// are JSON, which starts with '{'.
const snapshotVersion = 1

// Snapshot captures the store's whole state and returns a function that
// encodes it for Restore. Capturing is cheap: the data tree is cloned in
// O(1), copy-on-write, and only the small session table is copied. The
// returned function may run on another goroutine while the store keeps
// changing; it always encodes the state as it was when Snapshot returned.
//
// The encoding is
//
//	version (1) | key count | (key, value)... | session count | session...
//
// with keys in ascending order and each session as
//
//	clientID | firstPending | applied count | applied seq...
//
// in ascending clientID and seq order. Counts, firstPending and seqs are
// uvarints; keys, values and clientIDs are a uvarint length then the bytes.
func (s *Store) Snapshot() func() ([]byte, error) {
	s.mu.Lock() // clone gives the live tree a new owner, so it needs the write lock
	data, sess := s.data.clone(), s.sessions.clone()
	s.mu.Unlock()
	return func() ([]byte, error) {
		b := []byte{snapshotVersion}
		b = binary.AppendUvarint(b, uint64(data.len()))
		data.ascend(func(k string, v []byte) {
			b = appendString(b, k)
			b = appendBytes(b, v)
		})
		b = binary.AppendUvarint(b, uint64(len(sess)))
		for _, id := range slices.Sorted(maps.Keys(sess)) {
			b = appendString(b, id)
			b = binary.AppendUvarint(b, sess[id].FirstPending)
			b = binary.AppendUvarint(b, uint64(len(sess[id].Applied)))
			for _, seq := range slices.Sorted(maps.Keys(sess[id].Applied)) {
				b = binary.AppendUvarint(b, seq)
			}
		}
		return b, nil
	}
}

// Restore replaces the store's state with a Snapshot, or with a JSON
// snapshot written before the binary encoding.
func (s *Store) Restore(data []byte) error {
	decode := decodeSnapshot
	if len(data) > 0 && data[0] == '{' {
		decode = decodeJSONSnapshot
	}
	t, sess, err := decode(data)
	if err != nil {
		return fmt.Errorf("restore kv snapshot: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data, s.sessions = t, sess
	return nil
}

func decodeSnapshot(data []byte) (*tree, sessions, error) {
	d := decoder{b: data}
	if v := d.byte(); v != snapshotVersion {
		return nil, nil, fmt.Errorf("unknown snapshot version %d", v)
	}
	t := newTree(storeDegree)
	for n := d.uvarint(); n > 0 && d.err == nil; n-- {
		k := d.string()
		t.set(k, ownedCopy(d.bytes()))
	}
	sess := sessions{}
	for n := d.uvarint(); n > 0 && d.err == nil; n-- {
		id := d.string()
		s := &session{FirstPending: d.uvarint(), Applied: map[uint64]struct{}{}}
		for m := d.uvarint(); m > 0 && d.err == nil; m-- {
			s.Applied[d.uvarint()] = struct{}{}
		}
		sess[id] = s
	}
	if err := d.done(); err != nil {
		return nil, nil, err
	}
	return t, sess, nil
}

// jsonSnapshot is the snapshot encoding used before the binary one.
type jsonSnapshot struct {
	Data     map[string][]byte `json:"data"`
	Sessions sessions          `json:"sessions"`
}

func decodeJSONSnapshot(data []byte) (*tree, sessions, error) {
	snap := jsonSnapshot{Data: map[string][]byte{}, Sessions: sessions{}}
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, nil, err
	}
	for _, sess := range snap.Sessions {
		if sess.Applied == nil {
			sess.Applied = map[uint64]struct{}{}
		}
	}
	t := newTree(storeDegree)
	for k, v := range snap.Data {
		t.set(k, ownedCopy(v))
	}
	return t, snap.Sessions, nil
}
