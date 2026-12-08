package raft

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Storage is the durable storage a Node needs. *storage.Disk implements it.
// Each method returns only after its data is on stable storage.
type Storage interface {
	// Append adds records to the end of the log of records.
	Append(records [][]byte) error
	// Records returns all records, oldest first.
	Records() ([][]byte, error)
	// Rewrite atomically replaces all records.
	Rewrite(records [][]byte) error
	// Snapshot returns the saved snapshot, or nil if there is none.
	Snapshot() ([]byte, error)
	// SaveSnapshot atomically replaces the saved snapshot.
	SaveSnapshot(data []byte) error
}

// Record kinds. The WAL is a sequence of these; replaying it in order
// rebuilds currentTerm, votedFor and the log.
const (
	recordHardState byte = 1 // currentTerm, then votedFor
	recordEntry     byte = 2 // one log entry
)

var errBadRecord = errors.New("raft: malformed storage record")

// markHardStateChanged records that currentTerm or votedFor changed and
// must be saved before the next message goes out.
func (c *core) markHardStateChanged() { c.hardStateChanged = true }

// appendEntries adds entries to the log and queues them for saving.
func (c *core) appendEntries(entries ...Entry) {
	c.log.append(entries...)
	c.unsavedEntries = append(c.unsavedEntries, entries...)
}

// takeUnsaved returns the records that must be saved before any message in
// the outbox is sent (Figure 2: "updated on stable storage before
// responding to RPCs"), and clears them.
func (c *core) takeUnsaved() [][]byte {
	var records [][]byte
	if c.hardStateChanged {
		records = append(records, encodeHardState(c.currentTerm, c.votedFor))
		c.hardStateChanged = false
	}
	for _, e := range c.unsavedEntries {
		records = append(records, encodeEntry(e))
	}
	c.unsavedEntries = nil
	return records
}

// restore rebuilds persistent state from saved records. A saved entry
// replaces any entry at the same or a later index, mirroring the truncation
// that happened when it was first appended.
func (c *core) restore(records [][]byte) error {
	for _, r := range records {
		if len(r) == 0 {
			return errBadRecord
		}
		var err error
		switch r[0] {
		case recordHardState:
			c.currentTerm, c.votedFor, err = decodeHardState(r)
		case recordEntry:
			err = c.restoreEntry(r)
		default:
			err = fmt.Errorf("%w: kind %d", errBadRecord, r[0])
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *core) restoreEntry(r []byte) error {
	e, err := decodeEntry(r)
	if err != nil {
		return err
	}
	if e.Index < c.log.firstIndex() {
		return nil // covered by the snapshot; written before the WAL was rewritten
	}
	if e.Index > c.log.lastIndex()+1 {
		return fmt.Errorf("%w: entry %d does not follow log ending at %d", errBadRecord, e.Index, c.log.lastIndex())
	}
	c.log.truncateAfter(e.Index - 1)
	c.log.append(e)
	return nil
}

func encodeHardState(term uint64, votedFor string) []byte {
	b := []byte{recordHardState}
	b = binary.LittleEndian.AppendUint64(b, term)
	return append(b, votedFor...)
}

func decodeHardState(r []byte) (term uint64, votedFor string, err error) {
	if len(r) < 9 {
		return 0, "", errBadRecord
	}
	return binary.LittleEndian.Uint64(r[1:9]), string(r[9:]), nil
}

func encodeEntry(e Entry) []byte {
	b := []byte{recordEntry}
	b = binary.LittleEndian.AppendUint64(b, e.Index)
	b = binary.LittleEndian.AppendUint64(b, e.Term)
	return append(b, e.Data...)
}

func decodeEntry(r []byte) (Entry, error) {
	if len(r) < 17 {
		return Entry{}, errBadRecord
	}
	e := Entry{Index: binary.LittleEndian.Uint64(r[1:9]), Term: binary.LittleEndian.Uint64(r[9:17])}
	if len(r) > 17 {
		e.Data = append([]byte(nil), r[17:]...)
	}
	return e, nil
}

// save writes everything the core changed to st. After a new snapshot it
// saves the snapshot, then rewrites the WAL with what the snapshot doesn't
// cover. A crash between the two leaves the new snapshot and the old WAL,
// whose covered entries restore skips.
func (c *core) save(st Storage) error {
	if !c.unsavedSnapshot {
		records := c.takeUnsaved()
		if len(records) == 0 {
			return nil
		}
		return st.Append(records)
	}
	sentinel := c.log.entries[0]
	if err := st.SaveSnapshot(encodeSnapshot(sentinel.Index, sentinel.Term, c.snapshot)); err != nil {
		return err
	}
	records := [][]byte{encodeHardState(c.currentTerm, c.votedFor)}
	for _, e := range c.log.entries[1:] {
		records = append(records, encodeEntry(e))
	}
	if err := st.Rewrite(records); err != nil {
		return err
	}
	c.unsavedSnapshot = false
	c.hardStateChanged = false
	c.unsavedEntries = nil
	return nil
}

func loadSnapshot(st Storage) (*Snapshot, error) {
	data, err := st.Snapshot()
	if err != nil || data == nil {
		return nil, err
	}
	if len(data) < 16 {
		return nil, fmt.Errorf("%w: snapshot", errBadRecord)
	}
	return &Snapshot{
		LastIncludedIndex: binary.LittleEndian.Uint64(data[0:8]),
		LastIncludedTerm:  binary.LittleEndian.Uint64(data[8:16]),
		Data:              data[16:],
	}, nil
}

func encodeSnapshot(index, term uint64, data []byte) []byte {
	b := binary.LittleEndian.AppendUint64(nil, index)
	b = binary.LittleEndian.AppendUint64(b, term)
	return append(b, data...)
}
