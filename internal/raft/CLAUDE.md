# internal/raft/

**Responsibility:** Raft consensus, written from scratch: leader election, log replication, commit, and (stage 3) snapshots.
**Status:** ⬜ not started (begins at stage 1).
**May import:** standard library only.
**Spec:** the Raft paper, especially Figure 2. When code and paper disagree, the code is wrong unless a comment explains why.

## Rules

- **Use the paper's names exactly:** `currentTerm`, `votedFor`, `log`, `commitIndex`, `lastApplied`, `nextIndex`, `matchIndex`, `RequestVote`, `AppendEntries`.
- Cite the paper for non-obvious rules: `// §5.4.1: election restriction.`
- **Declares its own dependencies as interfaces** (log persistence, message sending). `internal/server` passes in `storage`- and `transport`-backed implementations. Tests use fakes and a simulated network.
- `currentTerm`, `votedFor` and log entries are persisted **before** replying to any RPC (§5, Figure 2 "Persistent state").
- Timers (election timeout, heartbeat) are injected, so tests run without real sleeps.
- Document the lock on every mutable field, and never hold the lock while sending an RPC.

When the design outgrows this file, add `internal/raft/ARCHITECTURE.md` and link it here.
