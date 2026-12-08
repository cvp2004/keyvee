package storage

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func mustOpen(t *testing.T, dir string) *Disk {
	t.Helper()
	d, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func strs(records [][]byte) []string {
	var out []string
	for _, r := range records {
		out = append(out, string(r))
	}
	return out
}

func records(t *testing.T, d *Disk) []string {
	t.Helper()
	rs, err := d.Records()
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	return strs(rs)
}

func TestAppendSurvivesReopen(t *testing.T) {
	dir := t.TempDir()
	d := mustOpen(t, dir)
	if err := d.Append([][]byte{[]byte("a"), []byte("bb")}); err != nil {
		t.Fatal(err)
	}
	if err := d.Append([][]byte{[]byte("ccc")}); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()

	if got := records(t, mustOpen(t, dir)); !slices.Equal(got, []string{"a", "bb", "ccc"}) {
		t.Fatalf("records after reopen = %v", got)
	}
}

func TestTornTailIsTruncatedOnOpen(t *testing.T) {
	dir := t.TempDir()
	d := mustOpen(t, dir)
	_ = d.Append([][]byte{[]byte("kept")})
	_ = d.Close()

	// A crash mid-write leaves a prefix of the next record.
	partial := encode([][]byte{[]byte("lost-in-crash")})[:10]
	appendRaw(t, filepath.Join(dir, walFile), partial)

	d = mustOpen(t, dir)
	if got := records(t, d); !slices.Equal(got, []string{"kept"}) {
		t.Fatalf("records = %v, want [kept]", got)
	}
	if err := d.Append([][]byte{[]byte("next")}); err != nil {
		t.Fatal(err)
	}
	if got := records(t, d); !slices.Equal(got, []string{"kept", "next"}) {
		t.Fatalf("records = %v, want [kept next]", got)
	}
}

func TestCorruptionBeforeTheTailIsAnError(t *testing.T) {
	dir := t.TempDir()
	d := mustOpen(t, dir)
	_ = d.Append([][]byte{[]byte("first"), []byte("second")})
	_ = d.Close()

	path := filepath.Join(dir, walFile)
	data, _ := os.ReadFile(path)
	data[headerLen] ^= 0xff // flip a byte in the first payload
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open error = %v, want ErrCorrupt", err)
	}
}

func TestRewriteReplacesWAL(t *testing.T) {
	dir := t.TempDir()
	d := mustOpen(t, dir)
	_ = d.Append([][]byte{[]byte("old1"), []byte("old2")})
	if err := d.Rewrite([][]byte{[]byte("new")}); err != nil {
		t.Fatal(err)
	}
	_ = d.Append([][]byte{[]byte("after")})
	_ = d.Close()

	if got := records(t, mustOpen(t, dir)); !slices.Equal(got, []string{"new", "after"}) {
		t.Fatalf("records = %v, want [new after]", got)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	dir := t.TempDir()
	d := mustOpen(t, dir)
	if snap, err := d.Snapshot(); snap != nil || err != nil {
		t.Fatalf("Snapshot on empty dir = %q, %v; want nil, nil", snap, err)
	}
	_ = d.SaveSnapshot([]byte("v1"))
	_ = d.SaveSnapshot([]byte("v2"))
	_ = d.Close()

	snap, err := mustOpen(t, dir).Snapshot()
	if err != nil || string(snap) != "v2" {
		t.Fatalf("Snapshot = %q, %v; want v2", snap, err)
	}
}

func TestCorruptSnapshotIsAnError(t *testing.T) {
	dir := t.TempDir()
	d := mustOpen(t, dir)
	_ = d.SaveSnapshot([]byte("precious"))
	path := filepath.Join(dir, snapshotFile)
	data, _ := os.ReadFile(path)
	data[len(data)-1] ^= 0xff
	_ = os.WriteFile(path, data, 0o644)

	if _, err := d.Snapshot(); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Snapshot error = %v, want ErrCorrupt", err)
	}
}

func appendRaw(t *testing.T, path string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
}
