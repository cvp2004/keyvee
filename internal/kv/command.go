package kv

import (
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

// Command is one write, as stored in the replicated log.
type Command struct {
	Op    Op     `json:"op"`
	Key   string `json:"key"`
	Value []byte `json:"value,omitempty"`
}

// Encode returns the bytes stored in a log entry for c.
func (c Command) Encode() ([]byte, error) {
	return json.Marshal(c)
}

// DecodeCommand parses bytes produced by Command.Encode.
func DecodeCommand(data []byte) (Command, error) {
	var c Command
	if err := json.Unmarshal(data, &c); err != nil {
		return Command{}, fmt.Errorf("decode command: %w", err)
	}
	return c, nil
}

// Apply runs c against the store. It is deterministic: every node that
// applies the same commands in the same order ends with the same state.
// It returns an error only for an unknown Op.
func (s *Store) Apply(c Command) error {
	switch c.Op {
	case OpPut:
		s.Put(c.Key, c.Value)
	case OpDelete:
		s.Delete(c.Key)
	default:
		return fmt.Errorf("unknown op %q", c.Op)
	}
	return nil
}
