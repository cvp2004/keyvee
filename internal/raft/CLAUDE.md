# internal/raft/

**Responsibility:** Raft consensus, written from scratch: leader election, log replication, commit, and (stage 3) snapshots.
**Status:** ✅ stage 1: leader election in `core`. Replication ⬜.
**May import:** standard library only.
**Spec:** the Raft paper, especially Figure 2. When code and paper disagree, the code is wrong unless a comment explains why.

## Design

- **`core` is deterministic and single-threaded.** It takes `tick()` and `step(Message)` and queues outgoing messages in an outbox (`takeMsgs`). It has no goroutines, clocks or network. Randomness comes from an injected `*rand.Rand`.
- **Tests run whole clusters in `sim_test.go`:** a seeded simulated network that can drop, delay and partition messages. The same seed replays the same run. `checkSafety` runs after every tick.

| File | Contents |
|---|---|
| `types.go` | `Role`, `MessageType`, `Entry`, `Message` |
| `log.go` | `raftLog`: in-memory log with a sentinel entry |
| `core.go` | `core` state, `tick`, `step`, role transitions |
| `election.go` | `campaign`, `RequestVote` handling (§5.2, §5.4.1) |
| `replication.go` | `AppendEntries` (heartbeats only in stage 1) |

## Rules

- **Use the paper's names exactly:** `currentTerm`, `votedFor`, `log`, `commitIndex`, `lastApplied`, `nextIndex`, `matchIndex`, `RequestVote`, `AppendEntries`.
- Cite the paper for non-obvious rules: `// §5.4.1: election restriction.`
- **Declares its own dependencies as interfaces** (log persistence, message sending). `internal/server` passes in `storage`- and `transport`-backed implementations. Tests use fakes and the simulated network.
- `currentTerm`, `votedFor` and log entries are persisted **before** replying to any RPC (§5, Figure 2 "Persistent state").
- Time is counted in ticks, so tests run without real sleeps.
- Never hold a lock while sending a message.
