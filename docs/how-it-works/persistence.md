---
title: Persistence and snapshots
parent: How it works
nav_order: 3
permalink: /how-it-works/persistence/
---

# Persistence and snapshots
{: .no_toc }

1. TOC
{:toc}

---

## What has to survive a crash

Raft (Figure 2) names exactly three things that must be on disk before a node replies to anyone:

| State | Why |
|---|---|
| `currentTerm` | A node mustn't go back in time and accept an old leader |
| `votedFor` | A node mustn't vote twice in one term |
| The log | A node mustn't "un-acknowledge" an entry it told the leader it had |

Everything else, including the commit index and the key-value map itself, can be rebuilt from those.

## Save before you send

The Raft logic in keyvee never writes to disk directly. It **queues** changes: "term changed", "these entries were appended". The `Node` wrapper then runs every operation in the same order:

```
lock → let Raft process the event → write queued changes + fsync → unlock → send messages → apply entries
```

Two properties fall out of that order:

1. **No message ever goes out before the state it depends on is durable.** A vote is fsynced before the "yes" is sent; an entry is fsynced before the "I have it".
2. **One event costs at most one fsync**, however many changes it made. Becoming a follower in a new term and granting a vote in the same step is one write, not two.

If the write fails (disk full, I/O error), the node stops. Nothing that depended on the lost write is sent.

## The on-disk format

keyvee has no on-disk tree or table. The data lives in memory (the B-tree described below), and the disk holds just enough to rebuild it after a crash: two files per node.

| File | Contents | Written how |
|---|---|---|
| `data/<id>/wal` | The write-ahead log: records, oldest first | Appended, then fsynced, before anything is acknowledged |
| `data/<id>/snapshot` | One record: the whole state at some log index. Absent until the first snapshot. | Replaced atomically (see [Snapshots and compaction](#snapshots-and-compaction)) |

The format has three layers, one per package.

### Layer 1: record framing (`internal/storage`)

Every record in both files:

```
┌──────────────────┬────────────────────────┬────────────────┐
│ length           │ CRC-32C of payload     │ payload        │
│ uint32, little-  │ uint32, little-endian  │ length bytes,  │
│ endian, 4 bytes  │ 4 bytes                │ at most 256 MiB│
└──────────────────┴────────────────────────┴────────────────┘
```

This package doesn't know what a payload means. The checksum is what lets it tell a torn write from corruption ([below](#torn-writes-and-corruption)).

### Layer 2: Raft's records (`internal/raft`)

All numbers are little-endian `uint64`.

| Record | Payload | Written when |
|---|---|---|
| Hard state | `01 │ term │ votedFor (text)` | The term or the vote changes |
| Log entry | `02 │ index │ term │ data` | An entry is appended. A leader's no-op has no data. |
| Snapshot (the `snapshot` file) | `lastIncludedIndex │ lastIncludedTerm │ state` | A snapshot is taken or installed |

The WAL is never edited in place. On startup the node replays it in order, and a later entry at index *i* replaces whatever was at *i* or after. That's exactly what happened in memory when a conflicting entry was overwritten, so truncations never require rewriting the file.

### Layer 3: commands and state (`internal/kv`), as JSON

An entry's `data` is one write:

```json
{"op":"put","key":"pet","value":"Y2F0","client_id":"8bbd86…","seq":1,"first_pending":1}
{"op":"delete","key":"pet","client_id":"782f75…","seq":1,"first_pending":1}
```

Values are bytes, so JSON carries them as base64 (`Y2F0` is `cat`). `client_id`, `seq` and `first_pending` make a retried write apply once ([Client sessions](reads-and-writes.md#client-sessions)). A snapshot's `state` is the whole store, also as JSON: `{"data": {key: base64 value, …}, "sessions": {client_id: {"first_pending": …, "applied": …}}}`.

### Binary or serialized? Both, nested

The WAL is a binary file, and each command inside it is JSON. The two binary layers are hand-written byte layouts: every field sits at a fixed position, written with `encoding/binary`. No general-purpose serializer such as `gob` or Protocol Buffers is involved. One `keyvee put pet cat` becomes:

```
binary framing    │ binary Raft header                │ JSON command, stored as raw bytes
──────────────────┼───────────────────────────────────┼──────────────────────────────────────
length │ CRC-32C  │ 02 │ index (8 B) │ term (8 B)     │ {"op":"put","key":"pet","value":"Y2F0",
4 B    │ 4 B      │ 1 B│             │                │  "client_id":"8bbd86…","seq":1,"first_pending":1}
```

Raft treats the JSON as an opaque byte slice: it copies the entry's data after its 17-byte header without looking inside. Only `internal/kv` decodes it, when the entry is applied. The hard-state record has no JSON at all: `01`, the term as 8 bytes, then the vote's node ID as raw text bytes.

### A real WAL, decoded

The first bytes of a node's `wal`, framing first, then payload:

```
0b000000 a2473940 │ 01 0100000000000000 6e31    hard state: term 1, voted for "n1"
0b000000 bcbd2f18 │ 01 0200000000000000 6e31    term 2, voted for "n1"
   … terms 3 and 4 the same …                   (n1 kept voting for itself)
11000000 c49435b6 │ 02 0100000000000000 04…     entry 1, term 4, no data: the new leader's no-op
```

To look at your own: `od -A d -t x1 data/n1/wal | head` shows the bytes, and `grep -a -o '{"op":[^}]*}' data/n1/wal` lists the commands.

### Why this shape

| Choice | Reason |
|---|---|
| Binary framing and Raft headers | Fixed-size fields make checksums and torn-write detection simple |
| JSON for commands and snapshots | Readable when debugging (`grep -a` shows the commands), the same encoding as the client API, and a new optional field doesn't break old records. The costs: values grow about 33% as base64, and field names repeat in every record. Neither matters at this scale; a smaller WAL would encode commands in binary too (length-prefixed key and value). |
| One WAL plus one snapshot, not an LSM tree or an on-disk B-tree | All data is in memory; disk only rebuilds it. The cost: data must fit in RAM. |

The storage package's own design notes (`internal/storage/ARCHITECTURE.md`) cover the details.

## Torn writes and corruption

A crash in the middle of an append can leave a partial record at the end of the file. That record was never fsynced, so nobody was ever told about it, and it's safe to discard. On startup:

| Found | Meaning | Action |
|---|---|---|
| Partial record at the end | Crash mid-append | Truncate it, carry on |
| Bad checksum on the **last** record | Crash mid-append (sector half-written) | Truncate it, carry on |
| Bad checksum with valid data after it | Real corruption | Refuse to start (`ErrCorrupt`) |

Refusing to start sounds harsh, but silently dropping a record from the middle of the log could make the node forget a vote or an acknowledged entry, and that breaks safety. A crashed node is something Raft handles; a node that lies is not.

## Snapshots and compaction

Without compaction, the log grows forever and restarts replay all of history. Every `SnapshotThreshold` applied entries (default 10,000), the applier:

1. asks the key-value store to **capture** a snapshot, between two applies, so it reflects exactly the entries applied so far;
2. **encodes** it (the whole state plus client sessions, as JSON) on a separate goroutine, while it carries on applying new entries;
3. when encoding finishes, hands it to Raft, which drops every log entry the snapshot covers.

Capturing is cheap because the store keeps its data in a **copy-on-write B-tree**, the same idea as the in-memory index in etcd. Cloning the tree takes constant time: the clone shares every node with the live tree, and the live tree copies a node only the first time a new write changes it. The encoder walks the frozen clone while writes go on. At 100,000 keys, capturing takes about 2 microseconds; encoding takes about 50 milliseconds, which writes used to wait for.

On disk this happens in a crash-safe order:

1. write the snapshot to `snapshot.tmp`, fsync, rename over `snapshot`;
2. write the remaining entries (and the hard state) to `wal.tmp`, fsync, rename over `wal`.

A crash between steps 1 and 2 leaves the new snapshot plus the **old** WAL. Replay skips entries the snapshot already covers, so the result is the same.

## InstallSnapshot: catching up a far-behind follower

If a follower was down for a long time, the entries it needs may already be compacted away on the leader. The leader sends its snapshot instead (`InstallSnapshot`, §7). The follower:

- keeps its entries after the snapshot if its log agrees with the snapshot's last entry,
- otherwise throws its log away and starts from the snapshot.

Snapshots can be large, so while one is in flight the leader **doesn't resend it on every heartbeat**. The follower gets plain heartbeats instead, which keep it from starting an election, and the snapshot is retried only after a full election timeout without a reply.

## Restart

A restarting node:

1. loads the snapshot, if any, into the key-value store;
2. replays the WAL on top: term, vote, and the remaining log;
3. starts as a follower with `commitIndex` = snapshot point.

It doesn't yet know which of its remaining entries are committed. It learns that from the leader, or as the new leader once its no-op commits, and applies them then. Until then its store may be behind, which is exactly why reads need the barrier described in [Reads and writes](reads-and-writes.md).
