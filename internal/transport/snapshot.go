package transport

import (
	"encoding/binary"
	"errors"
	"io"
	"net/http"

	"github.com/cvp2004/keyvee/internal/raft"
)

// SnapshotPath is where a node accepts InstallSnapshot from the leader: a
// POST whose body is one binary-encoded message (see installSnapshotHeader).
// A snapshot is the whole store, so it travels as raw bytes, not as base64
// inside a JSON batch.
const SnapshotPath = "/raft/v1/InstallSnapshot"

// installSnapshotVersion is the first byte of the body at SnapshotPath.
const installSnapshotVersion = 1

var errMalformedSnapshot = errors.New("malformed InstallSnapshot body")

// isInstallSnapshot reports whether m goes to SnapshotPath.
func isInstallSnapshot(m raft.Message) bool {
	return m.Type == raft.MsgInstallSnapshot && m.Snapshot != nil
}

// installSnapshotHeader encodes every field an InstallSnapshot message uses
// except the snapshot's data, which follows it unframed as the rest of the
// body:
//
//	version (1) | from | to | term | round | lastIncludedIndex | lastIncludedTerm | data
//
// from and to are a uvarint length then the bytes; the four numbers are
// u64 little-endian.
func installSnapshotHeader(m raft.Message) []byte {
	b := make([]byte, 0, 1+2*binary.MaxVarintLen64+len(m.From)+len(m.To)+4*8)
	b = append(b, installSnapshotVersion)
	b = binary.AppendUvarint(b, uint64(len(m.From)))
	b = append(b, m.From...)
	b = binary.AppendUvarint(b, uint64(len(m.To)))
	b = append(b, m.To...)
	b = binary.LittleEndian.AppendUint64(b, m.Term)
	b = binary.LittleEndian.AppendUint64(b, m.Round)
	b = binary.LittleEndian.AppendUint64(b, m.Snapshot.LastIncludedIndex)
	return binary.LittleEndian.AppendUint64(b, m.Snapshot.LastIncludedTerm)
}

// decodeInstallSnapshot parses a header from installSnapshotHeader and the
// data after it. The
// snapshot's Data aliases b.
func decodeInstallSnapshot(b []byte) (raft.Message, error) {
	if len(b) == 0 || b[0] != installSnapshotVersion {
		return raft.Message{}, errMalformedSnapshot
	}
	b = b[1:]
	from, b, ok := cutString(b)
	if !ok {
		return raft.Message{}, errMalformedSnapshot
	}
	to, b, ok := cutString(b)
	if !ok || len(b) < 4*8 {
		return raft.Message{}, errMalformedSnapshot
	}
	u64 := func(i int) uint64 { return binary.LittleEndian.Uint64(b[i*8:]) }
	return raft.Message{
		Type:  raft.MsgInstallSnapshot,
		From:  from,
		To:    to,
		Term:  u64(0),
		Round: u64(1),
		Snapshot: &raft.Snapshot{
			LastIncludedIndex: u64(2),
			LastIncludedTerm:  u64(3),
			Data:              b[4*8:],
		},
	}, nil
}

// cutString splits a uvarint-length-prefixed string off the front of b.
func cutString(b []byte) (s string, rest []byte, ok bool) {
	n, w := binary.Uvarint(b)
	if w <= 0 || n > uint64(len(b)-w) {
		return "", nil, false
	}
	b = b[w:]
	return string(b[:n]), b[n:], true
}

// snapshotHandler accepts InstallSnapshot bodies and steps them into node.
func snapshotHandler(node Stepper) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m, err := decodeInstallSnapshot(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		node.Step(m)
		w.WriteHeader(http.StatusNoContent)
	})
}
