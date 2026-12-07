# internal/storage/

**Responsibility:** durable persistence for a node: an append-only write-ahead log (WAL) and snapshot files.
**Status:** ⬜ not started (begins at stage 3).
**May import:** standard library only.

## Invariants

- **Durable means fsynced:** a write isn't reported as successful until it has been `fsync`ed.
- **Crash-safe:** a crash at any point leaves either the old state or the new state, never a mix. Files are replaced by writing a temp file, fsyncing it, renaming it, then fsyncing the directory.
- **Corruption is detected:** every WAL record carries a checksum. A torn final record (from a crash mid-write) is truncated on recovery; corruption anywhere else is an error.

## Rules

- Works in opaque `[]byte` records. It has no knowledge of Raft or kv types; `raft` encodes its own entries.
- Every file and directory path comes from the caller's config. Never hard-code paths.

When the on-disk format is defined, document it in `internal/storage/ARCHITECTURE.md` and link it here.
