---
title: Log replication
parent: How it works
nav_order: 2
permalink: /how-it-works/replication/
---

# Log replication
{: .no_toc }

1. TOC
{:toc}

---

## The log

Each node's log is a list of **entries**. Each entry has an **index** (its position, from 1), the **term** of the leader that created it, and some **data**: an encoded `Put` or `Delete`, or nothing for a no-op. Two facts make the log easy to reason about (§5.3):

- If two logs have an entry with the same index and term, they hold the same command.
- ...and every entry before it is identical too.

## What travels between nodes

Raft replicates **log entries**: the commands themselves. Files and in-memory data are never copied; each node builds its own from the entries it accepts.

| Thing | Replicated? | How |
|---|---|---|
| Log entries (the commands) | Yes | `AppendEntries`, below |
| The WAL file | No | Each node writes its own, fsyncing entries before it acknowledges them ([Persistence](persistence.md)) |
| `currentTerm`, `votedFor` | No | Each node's own election state, saved in its own WAL |
| `commitIndex` | Sent, not stored | Carried by every `AppendEntries`; relearned from the leader after a restart |
| The data (the in-memory B-tree) | Not directly | Each node applies the same committed entries in the same order, so the copies stay identical |
| A snapshot | Only to a follower too far behind | `InstallSnapshot`, when the entries it needs were already compacted away ([Persistence](persistence.md)) |

On the wire, every message goes over HTTP between the nodes' own ports:

| Message | Route | Body |
|---|---|---|
| `RequestVote`, `AppendEntries` and their replies | `POST /raft/v1/Messages` | A JSON array of up to 128 messages. Entry data (the binary commands) is base64 inside it. |
| `InstallSnapshot` | `POST /raft/v1/InstallSnapshot` | Binary: version, sender, receiver, term, read round, last included index and term, then the snapshot's raw bytes. A snapshot is the whole store, so it skips JSON's 33% base64 cost and isn't copied to be sent. |

Messages to one peer still go in order: a batch that contains a snapshot is sent as the messages before it, the snapshot, then the messages after it.

So the WAL files on three nodes are **not byte-for-byte identical**. They can hold uncommitted entries that were later overwritten, or have been compacted at different moments. What Raft guarantees is that the **committed** part of every log is the same, and only committed entries reach the data. A write's full path, client to disk to client, is in [A write, end to end](index.md#a-write-end-to-end).

## AppendEntries

The leader keeps a `nextIndex` for each follower: the next entry to send it. Each `AppendEntries` message carries:

| Field | Meaning |
|---|---|
| `prevLogIndex`, `prevLogTerm` | The entry just before the new ones |
| `entries` | Up to 64 new entries |
| `leaderCommit` | How far the leader has committed |

The follower accepts only if its own log has an entry at `prevLogIndex` with term `prevLogTerm`. That **consistency check**, applied by induction, is what guarantees the second fact above. On success it appends the entries, replacing any conflicting ones, and reports how far it now matches (`matchIndex`).

## Backing up after a mismatch

If the check fails, the leader must try again from earlier in the log. The paper's basic version steps back one entry per round trip, which is slow after a long partition. keyvee's followers send a hint, `ConflictIndex`:

- if the follower's log is too short, the index just past its end;
- otherwise, the first index of the conflicting entry's term.

The leader jumps straight there, skipping a whole term's worth of entries at once. It only ever moves `nextIndex` backwards on a rejection, so a delayed, stale rejection can't undo progress.

## When an entry is committed

The leader looks at how far each node matches its log (its own log counts) and finds the highest index stored on a majority. That index becomes the new `commitIndex`, **if its entry is from the current term**. Without that condition, an entry could be counted as committed and later overwritten. Figure 8 of the paper walks through the scenario, and the leader's no-op is what keeps this condition from stalling progress.

Followers learn the commit index from `leaderCommit` in the next message and commit up to it, but never beyond what they've verified matches the leader.

## Applying

Committed entries are handed, in index order, to one **applier** goroutine, the only code that touches the state machine. When the leader applies an entry it proposed, it answers the waiting client. If a leader change put a different entry in that slot, the client gets a retryable error instead. The two cases are told apart by comparing terms.

## Overwriting is allowed, but only uncommitted entries

A follower deletes an entry if the leader's entry at that index has a different term. That's safe: such an entry was never committed, or the leader would have it. As a tripwire, the follower panics if a leader ever asks it to overwrite an entry it knows is committed. That would be a safety bug, and the simulator would catch it long before production.

A delayed `AppendEntries` with an older, shorter batch must not truncate entries that arrived since, so a follower only truncates at an **actual conflict**, never just because a message is short.

## Batching on the wire

Raft messages travel as HTTP POSTs between nodes. Each peer has its own queue and sender goroutine, so a dead peer can't slow the others, and everything queued goes out in one request (up to 128 messages). If a queue fills up, new messages are dropped. That's fine: Raft already treats the network as lossy and resends anything that matters.
