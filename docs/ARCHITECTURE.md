---
title: Architecture
parent: Reference
nav_order: 2
permalink: /reference/architecture/
---

# Architecture

keyvee is a distributed, linearizable key-value store. A cluster of `keyveed` nodes keeps identical copies of a key → bytes map by agreeing on an ordered log of writes using Raft. Clients talk to the cluster through the `client` package or the `keyvee` CLI.

Status markers: ✅ implemented · 🧩 interface/stub only · ⬜ planned.

---

## 1. Components

| Package | Responsibility | Status |
|---|---|---|
| `api/` | Client–server wire contract: request/response types, error codes, limits, `api.KV` service interface | ✅ |
| `client/` | Public Go client: sends RPCs, retries, follows the leader, maps error codes to Go errors | ✅ |
| `cmd/keyvee/` | CLI: parses arguments, calls `client`, prints results | ✅ |
| `cmd/keyveed/` | Server binary: parses flags, starts `internal/server`, handles signals | ✅ |
| `internal/server/` | Composition root: builds and connects every component; implements `api.KV`; owns the node's lifecycle | ✅ |
| `internal/kv/` | State machine: an in-memory, ordered map (copy-on-write B-tree) that applies committed commands | ✅ |
| `internal/raft/` | Consensus: leader election, log replication, commit, snapshots, ReadIndex | ✅ |
| `internal/storage/` | Durability: write-ahead log and snapshot files | ✅ |
| `internal/transport/` | Networking: HTTP handlers for client RPCs and peer RPCs between nodes (JSON batches; `InstallSnapshot` as raw bytes) | ✅ |

Package-level rules live in each directory's `CLAUDE.md`.

---

## 2. Dependency rules

Arrows mean "imports". **Any import not shown here is forbidden.** All packages may import the standard library. `depguard` in `.golangci.yml` enforces this table, so change both together.

```mermaid
flowchart LR
    keyvee[cmd/keyvee] --> client
    client --> api
    keyveed[cmd/keyveed] --> server[internal/server]
    server --> api
    server --> kv[internal/kv]
    server --> raft[internal/raft]
    server --> storage[internal/storage]
    server --> transport[internal/transport]
    transport --> api
    transport --> raft
```

| Package | May import (within the module) |
|---|---|
| `api` | nothing |
| `client` | `api` |
| `cmd/keyvee` | `client` |
| `cmd/keyveed` | `internal/server` |
| `internal/server` | `api`, `internal/kv`, `internal/raft`, `internal/storage`, `internal/transport` |
| `internal/transport` | `api`, `internal/raft` (message types only) |
| `internal/raft` | nothing |
| `internal/kv` | nothing |
| `internal/storage` | nothing |

Why it's shaped this way:
- **`raft`, `kv` and `storage` import nothing from the module.** Each declares the interfaces it needs (e.g. raft's log storage and message sender), and `internal/server` passes in the implementations. The core logic can therefore be tested alone, with fakes and a simulated network.
- **`transport` depends on `api.KV`, not on `internal/server`.** That avoids an import cycle, because `server` imports `transport`.
- **The client side (`client`, `cmd/keyvee`) never touches `internal/`.** The Go compiler enforces this for outside code. For in-repo code, this rule does.

---

## 3. Request flow

### Egg stage (single node, no Raft)

```
keyvee put x 5
  → client.Put                         client/
  → POST /v1/Put {"key","value"}       wire format: docs/api.md
  → transport handler decodes          internal/transport
  → api.KV.Put                         implemented by internal/server
  → kv.Store applies the write         internal/kv
  ← 200 {}
```

### With Raft (stage 2 onward)

```
keyvee put x 5
  → client.Put → POST /v1/Put           any node
  → server.Put                         a follower forwards it to the leader: POST /raft/v1/Put
  → raft.Node.Propose                  leader appends the entry (kv.Command, binary) to its log
  → AppendEntries to followers          transport.Peers, batched HTTP POSTs to /raft/v1/Messages
  → committed once a majority has it    commitIndex advances (§5.3, §5.4.2)
  → applied to kv.Store in log order    on every node, by the raft applier goroutine
  ← Propose returns once the leader has applied it; the client gets 200 {}
```

### Reads (ReadIndex)

```
keyvee get x
  → server.Get → raft.Node.ReadIndex   on the leader; it must have committed an entry of its own term
                                       (a follower asks the leader: POST /raft/v1/ReadIndex)
  → readIndex = commitIndex; heartbeat round r to all peers
  → a majority echoes round r          proves it was still leader when the read arrived
  → WaitApplied(readIndex)             on the node answering: its store now holds every acknowledged write
  ← value from that node's kv.Store
```

Reads write nothing to the log, so they cost one heartbeat round trip, not a disk write. A follower read adds one HTTP round trip to the leader but serves the data from the follower's own copy (dissertation §6.4).

---

## 4. Key invariants

- **The state machine is deterministic.** Applying the same log to `kv.Store` on any node gives the same state, so `Apply` uses no clocks, randomness, I/O or map iteration order.
- **Durable before acknowledged.** A node doesn't send any message that depends on a vote or log entry until that change is fsynced (`raft.Node.update`).
- **Only committed entries are applied, in index order, exactly once per node.**
- **Writes are applied exactly once per client request** across retries, using `client_id` + `seq` (`internal/kv/session.go`).
- **The wire contract only changes compatibly.** Breaking changes go to `/v2` (see `docs/api.md`).

---

## 5. Decisions

| Topic | Decision | Record |
|---|---|---|
| Data model and wire format | Key `string` → value `[]byte`; RPC-style `POST /v1/<Method>` with JSON | [`docs/api.md`](api.md) |
| Consensus | Raft written from scratch, following the paper's Figure 2 | [README](https://github.com/cvp2004/keyvee#readme) |
| Dependencies | Standard library only, unless the owner approves an exception | [`docs/CODE_STANDARDS.md`](CODE_STANDARDS.md) §8 |
