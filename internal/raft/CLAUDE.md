# internal/raft/

**Responsibility:** Raft consensus, written from scratch: leader election, log replication, commit, persistence, snapshots, ReadIndex reads.
**Status:** ✅ all of the above, plus check-quorum. Not built: membership changes, pre-vote.
**May import:** standard library only.
**Spec:** the Raft paper, especially Figure 2, and §6.4 of Ongaro's dissertation (ReadIndex). When code and paper disagree, the code is wrong unless a comment explains why.
**Design:** [`ARCHITECTURE.md`](ARCHITECTURE.md): files, core vs Node, persistence order, snapshots, ReadIndex.

## Rules

- **Use the paper's names exactly:** `currentTerm`, `votedFor`, `log`, `commitIndex`, `lastApplied`, `nextIndex`, `matchIndex`, `RequestVote`, `AppendEntries`, `InstallSnapshot`, `lastIncludedIndex`.
- Cite the paper for non-obvious rules: `// §5.4.1: election restriction.`
- **`core` stays deterministic:** no goroutines, clocks, I/O or global randomness. Anything it needs comes in through `tick`, `step` or the injected `*rand.Rand`.
- **Change the log only through `appendEntries`** (or `compact`/`reset` for snapshots), never `log.append`, or the change won't be saved.
- **Save before you send.** `Node.update` saves queued changes before any message leaves or anything is applied. Never add a path that sends from inside the core's call.
- **Never hold `Node.mu` while sending** or calling the `StateMachine`.
- **Snapshot encoding runs concurrently with `Apply`** (see `ARCHITECTURE.md` § Snapshots). At most one is in flight; compact only at the index it captured.
- Declares its own dependencies as interfaces (`Storage`, `Sender`, `StateMachine`); `internal/server` passes in real implementations.
- Tests drive the core through `sim_test.go` (seeded, deterministic) and `Node` through `node_test.go`. Wait on `Changed()`/`waitFor`, never on sleeps.
- A new safety property gets a check in `sim` that runs after every step, not just one test.
