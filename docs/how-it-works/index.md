---
title: How it works
nav_order: 4
has_children: true
permalink: /how-it-works/
---

# How it works

This section follows a request through the system, then looks at each mechanism in turn. You don't need to know Raft beforehand; each page introduces what it uses.

## The big picture

A keyvee cluster is a few identical server processes (nodes). Each keeps its own full copy of the data. To stay identical, they agree on one ordered **log** of writes. Every node applies the same writes in the same order, so every node ends up in the same state. Raft is the protocol that gets them to agree on that log, even when some of them crash or can't reach each other.

At any moment, at most one node is the **leader**. Clients send everything to the leader, which:

1. appends each write to its log,
2. copies it to the other nodes (**followers**),
3. counts it **committed** once a majority has stored it,
4. applies it to its key-value map and replies.

If the leader dies, the others notice the silence and elect a new one.

```mermaid
flowchart LR
    CLI[keyvee CLI] --> Client[client package]
    Client -- "POST /v1/Put" --> L
    subgraph Cluster
        L[n1 leader]
        F2[n2 follower]
        F3[n3 follower]
        L -- "AppendEntries" --> F2
        L -- "AppendEntries" --> F3
    end
```

## Inside one node

```mermaid
flowchart TB
    T[transport: HTTP] -->|"client RPCs (api.KV)"| S[server]
    T -->|"peer messages"| R
    S -->|"Propose / ReadIndex"| R[raft.Node]
    R -->|"committed entries"| K[kv.Store]
    R -->|"WAL + snapshot"| D[storage.Disk]
    R -->|"messages to peers"| P[transport.Peers]
```

| Package | Job |
|---|---|
| `internal/transport` | HTTP: client RPCs at `/v1/<Method>`, peer messages at `/raft/v1/Messages`, snapshots as raw bytes at `/raft/v1/InstallSnapshot` |
| `internal/server` | Wires everything together and implements the API |
| `internal/raft` | Consensus: elections, replication, commit, snapshots, ReadIndex |
| `internal/kv` | The state machine: an ordered map from key to bytes (a copy-on-write B-tree), plus client sessions |
| `internal/storage` | The write-ahead log and the snapshot file on disk |

`raft`, `kv` and `storage` import nothing from each other. Each declares small interfaces for what it needs, and `server` plugs in the real implementations. That's what lets the Raft logic be tested on its own in a simulator ([Testing](../testing.md)).

## A write, end to end

```mermaid
sequenceDiagram
    participant C as Client
    participant L as Leader
    participant F as Followers
    participant D as Leader's disk
    C->>L: POST /v1/Put {key, value, client_id, seq}
    L->>D: append entry to WAL, fsync
    L->>F: AppendEntries(entry)
    F->>F: append + fsync
    F-->>L: success (matchIndex)
    Note over L: majority has it, so it's committed
    L->>L: apply to kv.Store
    L-->>C: 200 {}
```

## A read, end to end

```mermaid
sequenceDiagram
    participant C as Client
    participant L as Leader
    participant F as Followers
    C->>L: POST /v1/Get {key}
    Note over L: readIndex = commitIndex
    L->>F: heartbeat (round r)
    F-->>L: ack (round r)
    Note over L: majority acked, so I'm still leader
    L->>L: wait until applied ≥ readIndex
    L-->>C: 200 {value}
```

Reads don't go through the log or touch the disk. Why the heartbeat round is still needed is the subject of [Reads and writes](reads-and-writes.md).
