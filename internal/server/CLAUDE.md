# internal/server/

**Responsibility:** the composition root. Builds and connects every component of a node, implements `api.KV`, and owns the node's lifecycle (start, run, graceful shutdown).
**Status:** ✅ multi-node: writes go through Raft; linearizable reads via ReadIndex on every node (follower reads); followers forward writes; state survives restarts (`DataDir`).
**May import:** `api`, `internal/kv`, `internal/raft`, `internal/storage`, `internal/transport` + standard library.

## Files

| File | Contents |
|---|---|
| `server.go` | `Config`, `New` (wires kv, raft, transport), `Run`, the `stateMachine` adapter |
| `kv.go` | The `api.KV` methods; `apiError` maps raft and context errors to API codes |
| `cluster_test.go` | `testCluster`: real Servers on loopback ports; `kill`/`restart` while clients run; a retrying `do` |
| `linearizability_test.go` | A Wing & Gong style linearizability checker for per-key register histories |
| `chaos_test.go` | Concurrent clients + leader kills + whole-cluster restarts, history checked by the checker |

## Rules

- **Only this package constructs and connects other packages' concrete types.** Others receive their dependencies through constructors (see `docs/CODE_STANDARDS.md` §4, dependency inversion).
- Implements `api.KV`: validate → run through Raft → map errors with `apiError`. A write returns only after **the leader has applied it**. A read passes `readBarrier` before touching the store: ReadIndex (from the leader, if this node follows) + WaitApplied **on this node**.
- **Any node answers clients.** On `NOT_LEADER`, `viaLeader` forwards to the leader (`transport.Forwarder`); if that leader has stepped down too, the client gets `UNAVAILABLE` and retries here. With no known leader the answer is `UNAVAILABLE`.
- `leaderOnly` serves the forwarding endpoints: the `leader*` methods, which never forward.
- `New(cfg Config) (*Server, error)` builds everything and starts nothing. It claims the node's address **before** opening `DataDir`, so a duplicate of a running node fails without touching (or repairing) its WAL. `Run(ctx) error` starts everything and blocks until `ctx` is cancelled or a component fails, then waits for all of them.
- Every goroutine started here is stopped before `Run` returns.
- No global state: several `Server`s run in one process in the tests.
- Tests wait on `node.Changed()`, never on sleeps.
