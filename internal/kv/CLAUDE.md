# internal/kv/

**Responsibility:** the replicated state machine: an in-memory key → bytes map that applies committed commands.
**Status:** ✅ `Store` (`Get`/`Put`/`Delete`), `Command` + `Store.Apply` for replicated writes, client sessions (`session.go`), `Snapshot`/`Restore`.
**May import:** standard library only.

## Invariants

- **Deterministic:** the same sequence of commands produces the same state on every node. Applying a command uses no clocks, randomness, I/O, or map iteration order that affects results.
- **Concurrency-safe:** reads and writes may come from different goroutines. Document the lock on guarded fields.
- **Owns its data:** copy `[]byte` values on the way in and out, so callers can't modify stored state.

## Rules

- No knowledge of HTTP, Raft or `api` types. Return package-level sentinels (e.g. `ErrNotFound`). `internal/server` maps them to API codes.
- `Snapshot`/`Restore` encode the map **and the sessions** as JSON; without sessions a restored node would re-apply retries. `Restore` replaces all state; raft calls it only from its applier goroutine.
