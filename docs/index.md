---
title: Home
nav_order: 1
description: "keyvee: a distributed, linearizable key-value store on a from-scratch Raft, in Go."
permalink: /
---

# keyvee
{: .fs-9 }

A small distributed key-value store that stays correct when machines crash and networks misbehave. Built on an implementation of the Raft consensus algorithm written from scratch in Go.
{: .fs-6 .fw-300 }

[Get started](getting-started.md){: .btn .btn-primary .fs-5 .mb-4 .mb-md-0 .mr-2 }
[Using keyvee](user-guide/index.md){: .btn .fs-5 .mb-4 .mb-md-0 .mr-2 }
[How it works](how-it-works/index.md){: .btn .fs-5 .mb-4 .mb-md-0 }

---

## What it does

Run three `keyveed` processes and they behave like one reliable key-value store:

```
$ keyvee put name alice
$ keyvee get name
alice
$ keyvee delete name
$ keyvee status              # who's leading, and how far each node has got
```

Kill any one node and the cluster keeps answering. Kill all of them and restart, and every acknowledged write is still there.

## What "correct" means here

keyvee is **linearizable**: every operation behaves as if it happened at a single instant between the moment it was sent and the moment it returned, in one global order that all clients agree on. In practice:

- once a `Put` returns, every later `Get`, from any client and through any node, sees it (or a newer value);
- a `Get` never returns a value older than one already read;
- a write retried after a lost reply takes effect **once**, not twice.

These guarantees hold through leader crashes, restarts, lost, duplicated and reordered messages, and network partitions. [Testing](testing.md) explains how that's checked.

## What's inside

| Piece | What it does | Read more |
|---|---|---|
| Raft consensus | Leader election, log replication, commit | [Elections](how-it-works/elections.md), [Replication](how-it-works/replication.md) |
| Persistence | Write-ahead log, snapshots, crash recovery | [Persistence](how-it-works/persistence.md) |
| Linearizable client operations | ReadIndex reads, exactly-once writes | [Reads and writes](how-it-works/reads-and-writes.md) |
| Fault injection | A deterministic cluster simulator, plus a linearizability checker run against real servers | [Testing](testing.md) |

Everything uses only the Go standard library: no third-party modules at all.

## How it was built

keyvee is a learning project. Its owner, who was new to Go, set the direction, made the design calls and reviewed the work. The code and these docs were written by **Claude, an AI assistant**, working under that supervision and inside written guardrails: a code standard, per-package rules files, and a strict linter. [How this was built](process.md) describes the arrangement honestly, including what the human decided and what the AI did.

## Where to go next

- **Try it:** [Getting started](getting-started.md), then [Using keyvee](user-guide/index.md): every command with what it prints, for a single node and for a cluster
- **Understand it:** [How it works](how-it-works/index.md), then [Recovery scenarios](recovery.md)
- **Learn from it:** [Engineering challenges](engineering.md) and [Design decisions](decisions.md)
- **Look things up:** [Reference](reference/index.md): wire API, architecture, code standards
