# internal/server/

**Responsibility:** the composition root. Builds and connects every component of a node, implements `api.KV`, and owns the node's lifecycle (start, run, graceful shutdown).
**Status:** ✅ Egg stage: single node, operations run directly on `kv.Store`.
**May import:** `api`, `internal/kv`, `internal/raft`, `internal/storage`, `internal/transport` + standard library.

## Files

| File | Contents |
|---|---|
| `server.go` | `Config`, `New`, `Run` |
| `kv.go` | The `api.KV` methods: validate → run on the store → map errors to API codes |

## Rules

- **Only this package constructs and connects other packages' concrete types.** Others receive their dependencies through constructors (see `docs/CODE_STANDARDS.md` §4, dependency inversion).
- Implements `api.KV`: validate the request, run the operation (Egg: directly on `kv.Store`; later: through Raft), and return `*api.Error` values with the right `Code`.
- `New(cfg Config) (*Server, error)` builds everything and starts nothing. `Run(ctx) error` starts everything and blocks until `ctx` is cancelled, then shuts down in reverse order of startup.
- Every goroutine started here is stopped before `Run` returns.
- No global state: two `Server`s must be able to run in one process (the integration tests need this).
