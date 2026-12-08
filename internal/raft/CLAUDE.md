# internal/raft/

**Responsibility:** Raft consensus, written from scratch: leader election, log replication, commit, and (stage 3) snapshots.
**Status:** ✅ leader election, log replication, commit, persistence and restart, ReadIndex reads; `Node` runs a core with a real clock.
**May import:** standard library only.
**Spec:** the Raft paper, especially Figure 2. When code and paper disagree, the code is wrong unless a comment explains why.

## Design

- **`core` is deterministic and single-threaded.** It takes `tick()` and `step(Message)` and queues outgoing messages in an outbox (`takeMsgs`). It has no goroutines, clocks or network. Randomness comes from an injected `*rand.Rand`.
- **Tests run whole clusters in `sim_test.go`:** a seeded simulated network that can drop, delay and partition messages. The same seed replays the same run. `checkSafety` (one leader per term) runs after every tick; `apply` checks that no two nodes apply different entries at one index.

| File | Contents |
|---|---|
| `types.go` | `Role`, `MessageType`, `Entry`, `Message` |
| `log.go` | `raftLog`: in-memory log with a sentinel entry |
| `errors.go` | `ErrNotLeader`, `ErrDropped`, `ErrStopped` |
| `core.go` | `core` state, `tick`, `step`, role transitions |
| `election.go` | `campaign`, `RequestVote` handling (§5.2, §5.4.1) |
| `replication.go` | `AppendEntries`, conflict back-off, `maybeCommit` (§5.3, §5.4.2) |
| `node.go` | `Node`: public API (`Propose`, `Step`, `Status`, `Run`), `Sender`, `StateMachine` |
| `apply.go` | The applier goroutine: applies committed entries, resolves waiting proposals |
| `persist.go` | `Storage` interface; WAL record encoding; `takeUnsaved`, `restore` |
| `read.go` | ReadIndex (dissertation §6.4): `canServeReads`, `startRead`, `confirmedRound` |

## Rules

- **Use the paper's names exactly:** `currentTerm`, `votedFor`, `log`, `commitIndex`, `lastApplied`, `nextIndex`, `matchIndex`, `RequestVote`, `AppendEntries`.
- Cite the paper for non-obvious rules: `// §5.4.1: election restriction.`
- **Declares its own dependencies as interfaces** (log persistence, message sending). `internal/server` passes in `storage`- and `transport`-backed implementations. Tests use fakes and the simulated network.
- `currentTerm`, `votedFor` and log entries are persisted **before** replying to any RPC (§5, Figure 2 "Persistent state").
- Time is counted in ticks, so tests run without real sleeps.
- Never hold a lock while sending a message.

## Concurrency (`Node`)

- `Node.mu` guards the core and everything `Node` keeps about proposals. `update` runs a core call under the lock, then sends messages **after** unlocking.
- One applier goroutine is the only caller of `StateMachine`, in log order. A proposal resolves when its index is applied: `nil` if the term matches, else `ErrDropped`.
- `changed` is closed and replaced on every state change, so waiters can `select` on it together with a `ctx`.

## Persistence

- The core never writes. Changes to `currentTerm`/`votedFor` and appended entries are queued (`markHardStateChanged`, `appendEntries`) and `Node.update` saves them with **one** `Storage.Append` (one fsync) **before** sending any message or waking the applier.
- WAL records: `1|term|votedFor` (hard state) or `2|index|term|data` (entry). Replay applies them in order; an entry replaces any entry at the same or later index, which reproduces truncations without rewriting the file.
- `commitIndex` and `lastApplied` are not saved (Figure 2: volatile). After a restart the state machine starts empty and is rebuilt by re-applying entries as the leader re-announces the commit index.
- A failed save stops the node (`Run` returns the error). Nothing that depended on it is ever sent.
- Always change the log through `appendEntries`, never `log.append`, or the change won't be saved.
