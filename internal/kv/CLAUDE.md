# internal/kv/

**Responsibility:** the replicated state machine: an in-memory key → bytes map that applies committed commands.
**Status:** ✅ `Store` with `Get`/`Put`/`Delete`; `Command` (`Encode`/`DecodeCommand`) and `Store.Apply` for replicated writes.
**May import:** standard library only.

## Invariants

- **Deterministic:** the same sequence of commands produces the same state on every node. Applying a command uses no clocks, randomness, I/O, or map iteration order that affects results.
- **Concurrency-safe:** reads and writes may come from different goroutines. Document the lock on guarded fields.
- **Owns its data:** copy `[]byte` values on the way in and out, so callers can't modify stored state.

## Rules

- No knowledge of HTTP, Raft or `api` types. Return package-level sentinels (e.g. `ErrNotFound`). `internal/server` maps them to API codes.
- Snapshot/restore methods arrive in stage 3. Don't add them earlier.
