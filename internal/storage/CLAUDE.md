# internal/storage/

**Responsibility:** durable persistence for a node: an append-only write-ahead log (WAL) and snapshot files.
**Status:** ✅ `Disk`: WAL (`Append`, `Records`, `Rewrite`) and snapshot (`Snapshot`, `SaveSnapshot`).
**May import:** standard library only.
**On-disk format:** [`ARCHITECTURE.md`](ARCHITECTURE.md).

## Invariants

- **Durable means fsynced:** a write isn't reported as successful until it has been `fsync`ed.
- **Crash-safe:** a crash at any point leaves either the old state or the new state, never a mix. Files are replaced by writing a temp file, fsyncing it, renaming it, then fsyncing the directory.
- **Corruption is detected:** every record carries a CRC-32C. A torn final WAL record (from a crash mid-write) is truncated on `Open`; damage anywhere else is `ErrCorrupt`.

## Rules

- Works in opaque `[]byte` records. It has no knowledge of Raft or kv types; `raft` encodes its own entries.
- Every file and directory path comes from the caller's config. Never hard-code paths.
- Not safe for concurrent use: `raft.Node` calls it under its own lock.
- Windows: no `O_APPEND` (it blocks `Truncate`) and no directory fsync (unsupported; NTFS journals renames).
