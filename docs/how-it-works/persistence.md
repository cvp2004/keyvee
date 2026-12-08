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

## The write-ahead log (WAL)

One append-only file, `data/<id>/wal`. Each record is framed like this:

```
| length (4 bytes) | CRC-32C of payload (4 bytes) | payload |
```

Raft writes two kinds of payload: a **hard state** record (term + vote) and an **entry** record (index + term + data). On startup the node replays them in order. A later entry at index *i* replaces whatever was at *i* or after. That's exactly what happened in memory when a conflicting entry was overwritten, so truncations never require rewriting the file.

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
