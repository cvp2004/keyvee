# Storage on-disk format

A node's data directory holds two files. Both use the same record framing.

```
record := length (uint32 LE) | crc32c(payload) (uint32 LE) | payload (length bytes)
```

| File | Contents | How it's written |
|---|---|---|
| `wal` | Zero or more records, oldest first | `Append`: write at the end, `fsync`. `Rewrite`: atomic replace |
| `snapshot` | Exactly one record | `SaveSnapshot`: atomic replace |

**Atomic replace:** write `<name>.tmp`, `fsync` it, rename over `<name>`, `fsync` the directory. A crash leaves the old file or the new one; a leftover `.tmp` is overwritten next time.

## Recovery rules

| Damage found by `decode` | Meaning | Action |
|---|---|---|
| Fewer than 8 bytes left, or payload runs past end of file | Crash mid-append | Truncate the WAL to the last whole record (`Open`) |
| Bad checksum on the **last** record | Crash mid-append (sector partly written) | Truncate, as above |
| Bad checksum with more data after it | Disk corruption | `ErrCorrupt`; the node refuses to start |
| Length over 256 MiB | Corruption | `ErrCorrupt` |

Truncating a torn tail is safe because Raft only acknowledges an entry after `Append` returns, which is after `fsync`. A torn record was never acknowledged to anyone.

## Why this shape

- **Opaque records** keep the package independent of Raft. Raft decides what a record means (see `internal/raft/CLAUDE.md`).
- **One WAL file plus `Rewrite`**, not segmented files. Rewriting after a snapshot copies only the entries newer than the snapshot, which are few. Segments would save that copy but add file-set management this project doesn't need yet.
- **CRC-32C (Castagnoli)** is hardware-accelerated on modern CPUs and is what most storage engines use for this job.
