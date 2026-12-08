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
	if e.Index < c.log.firstIndex() || e.Index > c.log.lastIndex()+1 {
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
