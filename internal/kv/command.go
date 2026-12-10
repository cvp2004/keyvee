package kv

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
)

// Op is the kind of change a Command makes.
type Op string

// Operations a Command can carry.
const (
	OpPut    Op = "put"
	OpDelete Op = "delete"
)

// Command is one write, as stored in the replicated log. ClientID, Seq and
// FirstPending are optional; when ClientID is set, Apply runs the command at
// most once per (ClientID, Seq). The JSON tags only read logs written before
// the binary encoding.
type Command struct {
	Op           Op     `json:"op"`
	Key          string `json:"key"`
	Value        []byte `json:"value,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	Seq          uint64 `json:"seq,omitempty"`
	FirstPending uint64 `json:"first_pending,omitempty"`
}

// commandVersion is the first byte of an encoded Command. Older logs hold
// JSON commands, which start with '{'.
const commandVersion = 1

// opCodes and codeOps map each Op to its byte in the encoding.
var (
	opCodes = map[Op]byte{OpPut: 1, OpDelete: 2}
	codeOps = map[byte]Op{1: OpPut, 2: OpDelete}
)

// Encode returns the bytes stored in a log entry for c:
//
//	version (1) | op | key | value | clientID | seq | firstPending
//
// op is one byte; key, value and clientID are a uvarint length then the
// bytes; seq and firstPending are uvarints. It fails on an unknown Op.
func (c Command) Encode() ([]byte, error) {
	op, ok := opCodes[c.Op]
	if !ok {
		return nil, fmt.Errorf("encode command: unknown op %q", c.Op)
	}
	b := make([]byte, 0, 2+5*binary.MaxVarintLen64+len(c.Key)+len(c.Value)+len(c.ClientID))
	b = append(b, commandVersion, op)
	b = appendString(b, c.Key)
	b = appendBytes(b, c.Value)
	b = appendString(b, c.ClientID)
	b = binary.AppendUvarint(b, c.Seq)
	b = binary.AppendUvarint(b, c.FirstPending)
	return b, nil
}

// DecodeCommand parses bytes produced by Command.Encode, or a JSON command
// from an older log. The returned Value aliases data.
func DecodeCommand(data []byte) (Command, error) {
	if len(data) > 0 && data[0] == '{' {
		var c Command
		if err := json.Unmarshal(data, &c); err != nil {
			return Command{}, fmt.Errorf("decode command: %w", err)
		}
		return c, nil
	}
	d := decoder{b: data}
	if v := d.byte(); v != commandVersion {
		return Command{}, fmt.Errorf("decode command: unknown version %d", v)
	}
	code := d.byte()
	op, ok := codeOps[code]
	if !ok {
		return Command{}, fmt.Errorf("decode command: unknown op code %d", code)
	}
	var c Command
	c.Op = op
	c.Key = d.string()
	c.Value = d.bytes()
	c.ClientID = d.string()
	c.Seq = d.uvarint()
	c.FirstPending = d.uvarint()
	if err := d.done(); err != nil {
		return Command{}, fmt.Errorf("decode command: %w", err)
	}
	return c, nil
}

// Apply runs c against the store, unless c is a duplicate of a command from
// the same client that was already applied (see session.go). It is
// deterministic: every node that applies the same commands in the same
// order ends with the same state. It returns an error only for an unknown Op.
func (s *Store) Apply(c Command) error {
	if c.Op != OpPut && c.Op != OpDelete {
		return fmt.Errorf("unknown op %q", c.Op)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sessions.admit(c.ClientID, c.Seq, c.FirstPending) {
		return nil
	}
	if c.Op == OpPut {
		s.set(c.Key, c.Value)
	} else {
		s.data.delete(c.Key)
	}
	return nil
}
