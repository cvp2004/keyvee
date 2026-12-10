---
title: Design decisions
nav_order: 7
permalink: /decisions/
---

# Design decisions
{: .no_toc }

Each decision with the options that were on the table, what was chosen, and why. Designs were proposed by the AI and accepted, changed or rejected by the project's owner in review (see [How this was built](process.md)).
{: .fs-5 .fw-300 }

1. TOC
{:toc}

---

## Scope and tools

### Standard library only

| Considered | Chosen |
|---|---|
| gRPC, a Raft library (hashicorp/raft, etcd/raft), a storage engine (bbolt, Pebble) | **Go standard library only** |

The point of the project is to learn how these pieces work, and libraries would hide exactly the parts worth learning. It also keeps the build trivial: no `go.sum`, nothing to audit. The linter (`depguard`) fails the build on any third-party import.

### Grow in stages

Egg (one node, no Raft) → elections → replication → persistence → linearizable clients → fault injection. Each stage was built, tested and committed before the next began, so there was always a working system and a clean point to compare against when something broke.

## The API

### RPC-style JSON over HTTP, POST only

| Option | Verdict |
|---|---|
| REST (`GET /v1/kv/{key}`) | Rejected: no third-party HTTP clients to benefit; keys would need URL escaping; new operations don't map onto verbs |
| gRPC + Protobuf | Rejected *for now*: needs code generation and tooling. The RPC shape maps one-to-one, so switching later is cheap |
| Always HTTP 200 with errors in the body | Rejected: real status codes make failures visible to `curl -f` and logs |
| **`POST /v1/<Method>`, JSON bodies, error codes plus HTTP statuses** | **Chosen** |

The first draft was REST-style; it was switched in review. Nobody calls the HTTP API directly (only the Go client does), so there was no reason to spread parameters across verbs, paths and query strings. Full rationale: [API reference](api.md).

### Values are bytes, keys are strings

`[]byte` values hold anything, at the cost of base64 in JSON. String keys are readable in the CLI and work directly as Go map keys.

## Consensus

### Consistency over availability

| Option | Verdict |
|---|---|
| AP: every node answers during a partition; copies reconcile later (e.g. last-write-wins) | Rejected: reads could be stale and acknowledged writes could be overwritten |
| **CP: only a majority answers; every read is linearizable** | **Chosen**: it's what consensus provides, and what the project is for |

The cost: a minority side answers nothing, a failed leader means about a second without service, and every write and read waits for a majority. See [Consistency vs availability](how-it-works/cap.md).

### A deterministic core, wrapped by a live Node

| Option | Verdict |
|---|---|
| One goroutine per role, timers and channels everywhere (the common tutorial shape) | Rejected: untestable timing, unreproducible failures |
| An event-loop goroutine that owns all state | Viable, but tests still need real time or a fake clock |
| **A pure `core` driven by `tick` and `step`, plus a thin `Node`** | **Chosen**: a whole cluster can be simulated in one goroutine from a seed |

This one decision paid for itself many times; see [Engineering challenges](engineering.md#making-consensus-testable).

### One-way messages instead of request/response RPCs

Every Raft RPC is two separate messages (request, then reply), sent fire-and-forget. A reply is just another message the core steps. That matches how the simulator models the network: messages can be dropped, duplicated or reordered independently. It also means the transport never blocks a Raft decision on a network round trip.

### A mutex, and saving under the lock

`Node` serializes everything with one mutex and saves to disk while holding it. The faster alternative is a pipeline where disk writes and network sends overlap (etcd's `Ready` struct), but it is much harder to get right. Correctness first; throughput is good enough for this project. See [Engineering challenges](engineering.md#persist-before-you-speak-in-one-fsync).

### Check-quorum: yes. Pre-vote: no.

| Feature | Problem it solves | Decision |
|---|---|---|
| Check-quorum | A partitioned leader keeps accepting writes that can never commit, and clients only find out by timing out | **Added**: it's small and makes failover faster |
| Pre-vote | A node rejoining with a higher term forces one needless election | **Not added**: one extra election (under a second) is an acceptable cost for now |

### Leader no-op on election

Needed both for commit safety (§5.4.2: a leader only counts replicas for its own term's entries) and for ReadIndex (a leader must have committed in its term before serving reads).

## The state machine

### An ordered, copy-on-write B-tree in memory

| Option | Verdict |
|---|---|
| Go `map` (the original) | Fast, but unordered (no range scans), and a snapshot has to read the live map, so writes wait for the whole encode |
| Sorted slice | Ordered, but inserts and deletes cost O(n) |
| Immutable radix tree (Consul's `go-memdb`) | Free snapshots, but every write copies a whole path of nodes and allocates heavily |
| On-disk engine: LSM (RocksDB, Pebble) or B+tree (bbolt) | Data larger than RAM, but a project of its own, and not standard library |
| **In-memory B-tree with O(1) copy-on-write clones, as in etcd's index (`google/btree`)** | **Chosen**: O(log n) operations, ordered, and snapshots are captured in microseconds then encoded off the write path |

Data still has to fit in memory; that's unchanged. The degree is 32, as in etcd: nodes hold 31 to 63 items.

### Two-phase snapshots

Raft's `StateMachine.Snapshot` returns an encode function instead of bytes. The state is captured between two applies, so it matches the applied index exactly, and the slow part runs concurrently with later applies. The snapshot's format didn't change, so existing snapshot files still load.

## Persistence

### One WAL file plus a snapshot file

| Option | Verdict |
|---|---|
| Segmented WAL files, deleted as snapshots cover them | Rejected for now: file-set management isn't needed at this scale |
| An embedded database | Rejected: standard library only, and hides the interesting part |
| **One WAL, atomically rewritten after each snapshot** | **Chosen**: after a snapshot the remaining log is short, so the rewrite is cheap |

### Binary records throughout

WAL records are fixed binary layouts with a CRC-32C: compact, quick to scan, and checked for corruption. The commands inside them and the snapshot are hand-written binary too: a version byte, then uvarint-length-prefixed fields. `InstallSnapshot` sends the snapshot's bytes as they are, in its own HTTP request.

Snapshots and commands used to be JSON. That made the store about 37% bigger on disk, because values were base64 and field names repeated in every record. A snapshot sent to a follower was base64'd a second time inside the JSON peer batch, so it reached 1.83× the data's size. Measured with 1M keys and 100-byte values (108 MB raw):

| Option | Size | Encode | Decode | Verdict |
|---|---|---|---|---|
| JSON | 148 MB; 197 MB sent | 1.09 s | 1.01 s | Replaced. Readable, but the file is binary-framed anyway. |
| `gob` | 110 MB | 0.34 s | 0.47 s | Rejected: Go-only, and the format belongs to Go's encoder, not to us |
| Gzip on top | Depends on the data | +2.4 s | | Deferred: random bytes don't compress; worth measuring on real values |
| Protobuf, MessagePack | | | | Rejected: standard library only |
| **Hand-written binary** | **110 MB** | **0.09 s** | **0.05 s** | **Chosen**: the same approach as the WAL framing, and keys stream out of the B-tree already sorted |

The cost: the bytes aren't readable as text, and a new field means a new version byte. Readers still accept the JSON format, which always starts with `{`, so data directories from before the change keep working. Raft messages other than `InstallSnapshot` stay JSON: they are small, and a binary peer protocol is a separate change.

### Refuse to start on mid-log corruption

The alternative, skipping bad records, could make a node forget a vote or an acknowledged entry, which silently breaks safety. A node that won't start is something the cluster tolerates; a node that remembers wrongly is not.

## Client guarantees

### ReadIndex for reads

| Option | Cost per read | Correct when... | Verdict |
|---|---|---|---|
| Read straight from the leader's map | Nothing | Never, strictly: a deposed leader can serve stale data | The stage-2 code; replaced |
| Put reads in the log | A log entry and an fsync | Always | Rejected: makes reads as expensive as writes |
| Leader leases | Nothing | Clocks drift less than the lease margin | Rejected: correctness would depend on clocks |
| **ReadIndex** | One heartbeat round | Always | **Chosen** |

### Client sessions with a set of seqs

A "highest seq seen" design breaks when one client has concurrent requests. Keeping the set of applied seqs, trimmed by `first_pending`, handles concurrency at the cost of a slightly larger session record. Sessions never expire yet; that needs a deterministic clock in the log.

## Serving clients from any node

### Follower reads and write forwarding

| Option | Verdict |
|---|---|
| Followers answer `NOT_LEADER`; the client goes to the leader (the original design) | Correct and simple, but only the leader serves data, and a client can't work through one chosen node |
| Followers serve reads from their own copy, unchecked | Fast, but stale: you could write and then read the old value back |
| **Follower reads (dissertation §6.4) plus write forwarding** | **Chosen**: the follower gets a read index from the leader and serves the read from its own copy once it has applied that index; writes are forwarded |

The forwarding runs over the existing peer HTTP routes (`/raft/v1/...`), not through Raft messages. A follower read costs one extra round trip, and a forwarded write one extra hop. The client protocol didn't change: clients that follow `NOT_LEADER` hints still work.

### An interactive session

`keyvee shell` keeps one client for many commands, so the session keeps its client ID and its knowledge of the leader. Combined with any-node serving, `-endpoints localhost:7002 shell` is a session on n2.

## Tooling and process

### Plain CLI command names

The CLI's commands are named after what they do, the same words the API and the Go client use: `put`, `get`, `delete`, `status`, `shell`. An earlier version used themed names, which were more fun but made every example harder to follow, so they were replaced.

### No CLI commands for faults

Commands to kill a node and to run a fault scenario were planned and then dropped. Killing a process is the operating system's job (`scripts/cluster.sh kill n2`), and fault scenarios belong in the tests, where their results are actually checked.

### Strict lint, enforced in CI

`golangci-lint` enforces function size and complexity, at most four parameters, doc comments, comment style, no sleeps in tests, and the package dependency graph. Several designs here were shaped by it. For example, the `chaos` test struct exists because helper functions kept needing five parameters.

## Not built (yet)

| Feature | Why not |
|---|---|
| Membership changes (adding or removing nodes) | A large, subtle feature (joint consensus); the node set is fixed at startup |
| Sharding across several Raft groups | Out of scope for one consensus group |
| Session expiry | Needs a deterministic clock carried in the log |
| Snapshot chunking | Snapshots travel in one message; fine at this size |
| Metrics | `keyvee status` covers the basics |
| A storage engine for data larger than RAM | The data fits in memory at this scale; see the survey below |

### If data outgrows memory: a copy-on-write B+tree

Today keyvee keeps all data in memory and uses the disk only to rebuild it ([The on-disk format](how-it-works/persistence.md#the-on-disk-format)). Widely used stores fall into three families:

| Family | Examples | How they store data |
|---|---|---|
| In-memory state, log and snapshots | ZooKeeper; Consul and Nomad (go-memdb); Redis (RDB snapshots plus an append-only file) | Like keyvee today. Data must fit in RAM. |
| Copy-on-write B+tree on disk | etcd (bbolt); B-trees also in FoundationDB and DynamoDB | Pages are copied on write and a new root is swapped in atomically. Reads are one walk down the tree. |
| LSM tree | TiKV (RocksDB), CockroachDB (Pebble), Cassandra, ScyllaDB | Writes go to a memtable, then to sorted files merged in the background (compaction) |

| Option for keyvee | Verdict |
|---|---|
| Stay in memory | **Current**: right while data fits in RAM; ZooKeeper and Consul work this way |
| LSM tree | Rejected for now: its main gain, turning random writes into sequential ones, is already provided by the Raft WAL. Compaction, bloom filters and multi-level reads are a lot of machinery. Revisit for write-heavy data many times larger than RAM. |
| **Copy-on-write B+tree (the etcd/bbolt model)** | **The next step, if needed**: the in-memory tree's copy-on-write idea moved to disk pages |

Why the B+tree fits:

- **Lazy commits.** The Raft WAL already makes each write durable, so the data file can commit applied entries in batches (etcd does so every 100 ms or so). It records the last applied index; after a crash, only later log entries are replayed.
- **Cheap snapshots.** A read transaction is a frozen, consistent view of the file, so `InstallSnapshot` can stream it instead of encoding the whole store.
- **Less machinery than an LSM.** Pages, a free-page list and an atomic root swap.
- **Standard library only.** `os.File`'s `ReadAt` and `WriteAt` plus a small page cache. Memory-mapping, as bbolt does, would need OS-specific calls.

Its costs: every commit copies the path from leaf to root (batching softens it), freed pages must be tracked, and the file doesn't shrink by itself.
