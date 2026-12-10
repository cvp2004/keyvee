---
title: Engineering challenges
nav_order: 6
permalink: /engineering/
---

# Engineering challenges
{: .no_toc }

The problems that took real thought, including the bugs, and how they were solved. Most of these aren't in the Raft paper: they're what happens when a paper meets a real machine.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

---

## Making consensus testable

**Problem.** Distributed bugs show up only under specific timings: this message delayed, that node crashing at that moment. With goroutines, real timers and real sockets, you can't reproduce a failure, so you can't fix it with confidence.

**What we did.** The Raft logic is a plain struct, `core`, with no goroutines, no clock and no I/O. It has three inputs (`tick()`, `step(message)`, `propose(data)`) and its outputs are lists: messages to send, records to save, entries to apply. A thin `Node` adds the real world: a ticker, a mutex, the network, the disk.

With that split, the test suite can run five `core`s in one goroutine over a **simulated network** that drops, delays, duplicates and reorders messages, partitions nodes and crashes them, all driven by one random seed. The same seed always replays the same run, so `KEYVEE_SEED=17 go test ...` reproduces a failure exactly. After every simulated tick, the simulator checks Raft's core safety properties.

**Cost.** Two layers instead of one, and care that `Node` never sneaks I/O into the core's step. That rule is written into the package's `CLAUDE.md`.

## Persist before you speak, in one fsync

**Problem.** Raft's safety depends on a node writing its vote or new entries to disk *before* it tells anyone. But fsync is slow (milliseconds), and a naive design calls it several times per message: once for the new term, again for the vote.

**What we did.** The core never writes. It *queues* changes, and `Node.update` runs every event the same way: process it, save all queued changes with **one** fsync, and only then send messages and apply entries. Ordering is enforced in one place instead of being remembered at every call site. A failed write stops the node before anything dependent is sent.

**Trade-off.** Saving happens while holding the node's lock, which the project's own standards otherwise forbid ("never hold a lock during disk I/O"). It's a deliberate exception: the alternative is a pipeline (etcd's `Ready` design) that lets persistence and sending overlap safely, which is far more complex. The cost is throughput, not correctness.

## A stale read after restart

**Problem.** In stage 2, the leader answered `Get` from its own map. A test that restarted the **whole cluster** then read a key back failed intermittently: "key not found" for a key that was definitely committed.

**Diagnosis.** After a restart, every node's map is empty and is rebuilt as committed entries are re-applied. A node does learn it's leader quickly, but re-applying takes a moment, and in that window it answered from a half-built map. The same root cause, "the leader's map may be behind", also covers the better-known case of a deposed leader serving stale data.

**Fix.** ReadIndex ([Reads and writes](how-it-works/reads-and-writes.md)): wait for a commit in the current term, confirm leadership with a heartbeat round, and **wait until applied** before reading. The failing test was kept as a regression test.

## Duplicates from one busy client

**Problem.** Deduplicating retries is textbook: remember each client's highest sequence number and ignore anything lower. But keyvee's client is safe for concurrent use, so one client can have `seq 5` and `seq 6` in flight at once. If 6 commits first, "ignore anything lower" discards 5, a write that never ran.

**What we did.** Keep the **set** of applied seqs per client, plus `first_pending`: the client's promise that it has an answer for every lower seq. The server can then forget everything below that point, so the set stays small. A test commits seq 2 before seq 1 and checks that both apply.

## Snapshots that never arrive

**Problem.** When a follower needs a snapshot, the naive leader sends it on every heartbeat, every 100ms. A multi-megabyte snapshot sent that often saturates the link and can stop any one copy from finishing.

**What we did.** Mark a snapshot as in flight for one election timeout. During that time the follower gets plain heartbeats, so it doesn't start an election, but no new copy of the snapshot. Any reply from the follower clears the mark.

## Snapshots that stalled every write

**Problem.** Snapshots were taken on the applier goroutine, the one that applies committed writes. Encoding the whole store takes time proportional to its size (then about 50ms at 100,000 keys, as JSON), and every write waiting to be applied, and every client waiting on it, sat out that pause. Encoding on another goroutine isn't enough on its own: the encoder would read the store while the applier changes it.

**What we did.** We followed etcd: the store keeps its data in an ordered **B-tree with copy-on-write clones** (etcd uses `google/btree`; ours is written from scratch, since the project uses only the standard library). Snapshotting is now two steps:

1. **Capture**, on the applier, between two applies: clone the tree in O(1) and copy the small session table. About 2µs at 100,000 keys.
2. **Encode** the frozen clone on a separate goroutine while applying continues, then compact the log at the index that was captured.

The clone works because each node records which tree owns it. Cloning gives both trees new owners, so every existing node becomes shared, and a tree copies a shared node the first time it changes it. Neither tree ever changes a node in place once the other can see it.

**How we know it works.** A randomized test runs thousands of inserts and deletes against a plain map at B-tree degree 2, where every split, borrow and merge happens constantly, and checks the tree's invariants after each one. Another changes both a tree and its clone and checks that neither sees the other's changes. As a mutation test, turning copy-on-write off makes that test fail. A Raft test blocks a snapshot's encoding and checks that writes still apply.

**What it doesn't fix.** Writing the encoded snapshot to disk still happens under the node's lock, like every other save. The ordered tree also makes range scans possible, but the API doesn't offer one yet.

## A snapshot twice the size of the data

**Problem.** Snapshots and commands were JSON, so every value was base64 (+33%) and every record repeated its field names. Sending a snapshot to a lagging follower was worse: the peer transport is JSON too, so the snapshot, already base64 inside, was base64'd again. A snapshot of 108 MB of data was 148 MB on disk and 197 MB on the wire, and took over a second to encode.

**What we did.** Hand-written binary for both, the same approach as the WAL framing: a version byte, then uvarint-length-prefixed fields. The snapshot streams straight out of the B-tree in key order, with no intermediate map. `InstallSnapshot` gets its own route, `/raft/v1/InstallSnapshot`, whose body is a small binary header followed by the snapshot's bytes, streamed without a copy. The same snapshot is now 110 MB everywhere and encodes in 0.09 s. Commands shrank too: a typical `put` went from 118 bytes to 50.

**Compatibility.** JSON always starts with `{`, and the binary formats start with version `01`, so the readers tell them apart and still accept the old format. Existing data directories load unchanged, and a WAL can hold both kinds of entries. Tests cover truncation at every byte, trailing bytes, unknown versions, and the old JSON.

**Trade-off.** `grep` no longer finds commands as JSON, and a new field needs a new version byte instead of just appearing.

## A snapshot that never reached the state machine

**Problem.** A new test for follower reads failed every time, always at log indexes 16, 32 or 64: exactly where the test cluster took snapshots. The follower knew index 16 was committed, yet had applied only up to 15, and waited for 16 until the test timed out.

**Diagnosis.** A goroutine dump showed the follower's applier idle, waiting to be woken. The leader had committed entry 16 with the *other* follower's acknowledgement, compacted its log at 16 straight away, and sent this follower the **snapshot** instead of the entry. Installing a snapshot moves Raft's record of what was handed to the application (`lastApplied`) up to the commit index. The node only woke the applier when `commitIndex > lastApplied`, which was now false, so the snapshot sat unapplied until the next write happened to wake it.

It had been there since snapshots were added. Every earlier test wrote again soon after, which hid it; a follower read waits for exactly that index and nothing else.

**Fix.** Wake the applier when there are new entries **or** a snapshot to apply (`core.hasWorkToApply`). A `Node` test installs a snapshot with nothing after it and fails without the fix.

## Windows

The project was developed on Windows, which surfaced three behaviours that Linux-centric references don't mention:

| Symptom | Cause | Fix |
|---|---|---|
| `Access is denied` truncating a torn WAL tail | A file opened with `O_APPEND` on Windows has append-only rights, which don't include truncation | Open read-write and seek to the end; the WAL has a single writer, so it's equivalent |
| Can't fsync a directory | Windows doesn't support it | Skip it on Windows: NTFS journals renames, which is the guarantee the directory fsync provides on Linux |
| A node took exactly 5s to shut down | `http.Server.Shutdown` treats a connection that hasn't sent a request yet as busy until it's 5 seconds old, and peers open those all the time | Wait up to 1s gracefully, then close connections outright |

## Tests that waited for the wrong thing

**Problem.** The first cluster tests were flaky about one run in fifteen. One asked node n1 "who's the leader?" right after a write, but n1 could be the one follower that hadn't heard yet. Another expected a single node to be leader immediately, but it waited for its first tick.

**What we did.** No sleeps anywhere (the linter enforces this). Tests wait on a `Changed()` channel that closes on every state change, and re-check their condition. Waits express *what* must be true ("n3 knows the leader"), not *how long* to wait. The lone-node case turned into a product fix: a single node now elects itself on its first tick instead of waiting out a timeout. Timing-sensitive tests are run repeatedly (`go test -count=30`) whenever they change.

## Is the linearizability test actually testing anything?

**Problem.** A test that says "linearizable" is only worth something if it would say "not linearizable" for a broken system.

**What we did.** The checker has its own tests, including histories it must **reject**. Then, as a mutation test, we deliberately broke the server and ran the chaos test against the broken version:

| Mutation | Caught? |
|---|---|
| Remove the read barrier entirely (the original stage-2 code) | Yes, in about 2 runs out of 5 |
| Keep ReadIndex but skip "wait until applied" | No |
| Disable write deduplication | No |

The second and third are real bugs that this test is simply too coarse to hit: the timing windows are microseconds wide, and four clients on two keys rarely line up inside them. They are covered by targeted tests instead (the restart regression test, the state-machine dedup tests). We'd rather record this than claim the chaos test proves more than it does.

The same applies to follower reads. Skipping "wait until applied" on a follower was caught only once in three runs by a 50-write version of its test; at 200 writes, `TestFollowerReadSeesEveryAcknowledgedWrite` caught it in 5 runs out of 5.
