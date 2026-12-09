---
title: Testing
nav_order: 7
permalink: /testing/
---

# Testing and fault injection
{: .no_toc }

About 3,300 lines of Go, and about 2,900 lines of tests across 82 test functions. Here is what each layer of tests is for, and what none of them cover.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

---

## The layers

| Layer | Where | What it runs | Catches |
|---|---|---|---|
| Unit | every package | One type through its public API | Logic errors in one component |
| Simulation | `internal/raft/sim_test.go`, `fault_test.go` | Whole clusters of Raft cores on a fake, seeded network | Consensus bugs under any interleaving of faults |
| Live node | `internal/raft/node_test.go` | Real `Node`s with goroutines and timers, in-memory transport | Concurrency bugs in the wrapper |
| Cluster | `internal/server/*_test.go` | Real servers over loopback HTTP, real disks | Integration bugs: HTTP, persistence, restarts, forwarding and follower reads |
| Chaos | `internal/server/chaos_test.go` | Concurrent clients while leaders are killed, history checked for linearizability | What clients actually observe |

## The simulator

The Raft logic is deterministic and has no goroutines ([why](engineering.md#making-consensus-testable)), so a test can run five nodes in a single goroutine and decide, message by message, what the network does:

| Fault | How |
|---|---|
| Lost messages | `dropRate` |
| Duplicated messages | `dupRate` |
| Delays, which also reorder messages | `maxDelay` |
| Partitions | `partition(groups...)`, `heal()` |
| One-way link failures | `blocked[{from, to}]` |
| Crash, then restart from saved state | `crash(id)`, `restart(id)` |
| Log compaction and InstallSnapshot | `snapshotEvery` |

After **every** tick and every delivered message, the simulator checks two of Raft's safety properties:

- **Election safety:** no term ever has two leaders.
- **State machine safety:** no two nodes ever apply different entries at the same index, and each node applies in index order.

So a violation is caught at the step where it happens, not just in the final state.

The broadest test, `TestRandomFaultsNeverBreakSafety`, runs 50 seeds. Each one mixes every fault above with a steady stream of writes, heals everything, and then requires the cluster to accept one more write and every node to have applied exactly the same sequence.

### Replaying a failure

Every randomized test takes its seeds from one helper. Set `KEYVEE_SEED` to run just one, exactly as it ran before:

```
KEYVEE_SEED=17 go test ./internal/raft -run TestRandomFaultsNeverBreakSafety -v
```

## End-to-end linearizability under crashes

`TestLinearizableUnderLeaderCrashes` is the test closest to "does this actually work?":

1. Start a real 3-node cluster.
2. Four client goroutines do 40 random reads, writes and deletes each, on two keys, with sessions like the real client.
3. Meanwhile the test kills the leader every 12 operations and restarts it 12 operations later. Every third time it restarts the **whole cluster** instead.
4. Every operation is recorded with call and return times from a shared logical clock. A write that never got a definite answer is recorded as "may or may not have happened".
5. A checker searches for a sequential order of each key's operations that respects real time and register semantics (the Wing & Gong algorithm, with memoization). If none exists, the test fails and prints the history.

### Testing the test

The checker has its own tests, including histories it must **reject**. And because "it passed" proves nothing if the test can't fail, we ran it against deliberately broken servers. The results, including the mutations it misses, are in [Engineering challenges](engineering.md#is-the-linearizability-test-actually-testing-anything). In short: the chaos test is a net that samples behaviour, and the simulator's per-step invariants are the deterministic layer.

## Rules every test follows

- **No sleeping.** The linter rejects `time.Sleep` in tests. Tests wait on a channel that closes on every state change, then re-check their condition.
- **Behaviour through public APIs**, except for the simulator, which deliberately drives the internal core.
- **Hand-written fakes** that keep the real contract (an in-memory disk that survives a "crash", a channel network that can cut a node off). No mocking frameworks.
- **Names say what's checked:** `TestRestartedNodeDoesNotVoteTwiceInATerm`, `TestDeposedLeaderCannotConfirmRead`.
- Bug fixes come with a test that failed before the fix.

## Running them

```
go test ./...                     # everything, a few seconds
go test -short ./...              # skips the chaos test
go test -race ./...               # race detector; needs cgo and a 64-bit C compiler
go test -count=30 ./internal/server/   # shake out timing flakiness
```

CI runs `golangci-lint`, the TODO-format check, the build, and `go test -race ./...` on every push.

## What isn't tested

Being explicit about gaps:

- **A crash between saving a snapshot and rewriting the WAL** is safe by construction (replay skips covered entries) but isn't injected at that exact point.
- **Real disk failures** (fsync lying, bit rot) are simulated only by flipping bytes in files.
- **Clock behaviour.** Nothing depends on synchronized clocks, but nothing tests skewed tick rates between nodes either.
- **Performance.** Only the key-value store has micro-benchmarks (`go test ./internal/kv -bench .`: snapshot capture vs encode, and `Get`). There are no end-to-end throughput or latency benchmarks; the design favours clarity over speed.
- **The race detector** runs only in CI: the development machine has no 64-bit C compiler for cgo.
