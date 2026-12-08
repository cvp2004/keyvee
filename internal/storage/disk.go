package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// File names inside the data directory.
const (
	walFile      = "wal"
	snapshotFile = "snapshot"
	tmpSuffix    = ".tmp"
)

// headerLen is the size of a record header: payload length, then CRC-32C of
// the payload, both little-endian uint32.
const headerLen = 8

// maxRecordLen rejects absurd lengths, which can only come from corruption.
const maxRecordLen = 256 << 20

// ErrCorrupt means a file failed its checksum somewhere other than a torn
// final WAL record.
var ErrCorrupt = errors.New("storage: data is corrupt")

var crcTable = crc32.MakeTable(crc32.Castagnoli)

// Disk stores a write-ahead log of opaque records and one snapshot in a
// directory. Every write is fsynced before it returns. It is not safe for
// concurrent use; its one caller (raft) serializes access.
type Disk struct {
	dir string
	wal *os.File // positioned at the end; writes append
}

// Open opens (creating if needed) the data directory dir. If the last WAL
// record is torn, as after a crash mid-write, Open truncates it.
func Open(dir string) (*Disk, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("storage: create %s: %w", dir, err)
	}
	path := filepath.Join(dir, walFile)
	// Not O_APPEND: Windows can't truncate a file opened for append only.
	// Disk is the only writer, so writing at the end offset is equivalent.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("storage: open wal: %w", err)
	}
	d := &Disk{dir: dir, wal: f}
	if err := d.repairTail(); err != nil {
		_ = f.Close()
		return nil, err
	}
	return d, nil
}

// Append durably appends records to the WAL, in order.
func (d *Disk) Append(records [][]byte) error {
	if _, err := d.wal.Write(encode(records)); err != nil {
		return fmt.Errorf("storage: append: %w", err)
	}
	if err := d.wal.Sync(); err != nil {
		return fmt.Errorf("storage: sync wal: %w", err)
	}
	return nil
}

// Records returns every record in the WAL, oldest first.
func (d *Disk) Records() ([][]byte, error) {
	data, err := os.ReadFile(filepath.Join(d.dir, walFile))
	if err != nil {
		return nil, fmt.Errorf("storage: read wal: %w", err)
	}
	records, valid, err := decode(data)
	if err != nil {
		return nil, err
	}
	if valid != len(data) {
		return nil, fmt.Errorf("%w: torn wal record at offset %d", ErrCorrupt, valid)
	}
	return records, nil
}

// Rewrite atomically replaces the whole WAL with records. A crash leaves
// either the old WAL or the new one.
func (d *Disk) Rewrite(records [][]byte) error {
	path := filepath.Join(d.dir, walFile)
	if err := writeAtomic(path, encode(records), d.wal.Close); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("storage: reopen wal: %w", err)
	}
	d.wal = f
	return seekEnd(f)
}

// Snapshot returns the saved snapshot, or nil if there is none.
func (d *Disk) Snapshot() ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(d.dir, snapshotFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("storage: read snapshot: %w", err)
	}
	records, valid, err := decode(data)
	if err != nil || valid != len(data) || len(records) != 1 {
		return nil, fmt.Errorf("%w: snapshot file", ErrCorrupt)
	}
	return records[0], nil
}

// SaveSnapshot atomically replaces the snapshot with data.
func (d *Disk) SaveSnapshot(data []byte) error {
	return writeAtomic(filepath.Join(d.dir, snapshotFile), encode([][]byte{data}), nil)
}

// Close closes the WAL.
func (d *Disk) Close() error {
	return d.wal.Close()
}

// repairTail truncates a torn final record and fails on any other damage.
func (d *Disk) repairTail() error {
	data, err := io.ReadAll(io.NewSectionReader(d.wal, 0, 1<<62))
	if err != nil {
		return fmt.Errorf("storage: read wal: %w", err)
	}
	_, valid, err := decode(data)
	if err != nil {
		return err
	}
	if valid < len(data) {
		if err := d.wal.Truncate(int64(valid)); err != nil {
			return fmt.Errorf("storage: truncate torn wal tail: %w", err)
		}
		if err := d.wal.Sync(); err != nil {
			return fmt.Errorf("storage: sync wal: %w", err)
		}
	}
	return seekEnd(d.wal)
}

func seekEnd(f *os.File) error {
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		return fmt.Errorf("storage: seek wal: %w", err)
	}
	return nil
}

// encode frames each record with its length and checksum.
func encode(records [][]byte) []byte {
	var buf bytes.Buffer
	for _, r := range records {
		var h [headerLen]byte
		binary.LittleEndian.PutUint32(h[0:4], uint32(len(r)))
		binary.LittleEndian.PutUint32(h[4:8], crc32.Checksum(r, crcTable))
		buf.Write(h[:])
		buf.Write(r)
	}
	return buf.Bytes()
}

// decode parses framed records and returns them with the length of the intact
// prefix.
// Damage that reaches the end of data is a torn write: decode stops there
// without error. Damage followed by more data returns ErrCorrupt.
func decode(data []byte) (records [][]byte, valid int, err error) {
	for off := 0; off < len(data); {
		if len(data)-off < headerLen {
			return records, off, nil
		}
		n := int(binary.LittleEndian.Uint32(data[off : off+4]))
		sum := binary.LittleEndian.Uint32(data[off+4 : off+8])
		end := off + headerLen + n
		if n > maxRecordLen {
			return nil, off, fmt.Errorf("%w: record length %d at offset %d", ErrCorrupt, n, off)
		}
		if end > len(data) {
			return records, off, nil
		}
		payload := data[off+headerLen : end]
		if crc32.Checksum(payload, crcTable) != sum {
			if end == len(data) {
				return records, off, nil
			}
			return nil, off, fmt.Errorf("%w: checksum mismatch at offset %d", ErrCorrupt, off)
		}
		records = append(records, payload)
		off = end
	}
	return records, len(data), nil
}

// writeAtomic replaces path with data: write a temp file, fsync it, run
// beforeRename (if any), rename it over path, fsync the directory.
func writeAtomic(path string, data []byte, beforeRename func() error) error {
	tmp := path + tmpSuffix
	if err := writeSynced(tmp, data); err != nil {
		return err
	}
	if beforeRename != nil {
		if err := beforeRename(); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("storage: rename %s: %w", tmp, err)
	}
	return syncDir(filepath.Dir(path))
}

func writeSynced(path string, data []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("storage: create %s: %w", path, err)
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("storage: write %s: %w", path, err)
	}
	return nil
}

// syncDir makes a rename in dir durable. Windows can't fsync a directory and
// NTFS journals renames, so it is skipped there.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("storage: open dir: %w", err)
	}
	err = f.Sync()
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("storage: sync dir: %w", err)
	}
	return nil
}
