# internal/transport/

**Responsibility:** networking. Serves client RPCs (`POST /v1/<Method>`) over HTTP, and (stage 1+) carries Raft peer RPCs between nodes.
**Status:** ✅ client RPC handlers (`NewHandler`) and graceful `Serve`. Peer RPCs ⬜.
**May import:** `api`, `internal/raft` (message types only) + standard library.
**Spec:** `docs/api.md` §2.

## Files

| File | Contents |
|---|---|
| `http.go` | `NewHandler`: one generic `rpc` adapter per `api.KV` method; error encoding |
| `serve.go` | `Serve(ctx, listener, handler)`: runs an `http.Server`, shuts down when `ctx` ends |

## Rules

- **Handlers depend on the `api.KV` interface, never on `internal/server`** (that would be an import cycle).
- A handler does exactly this: check the method is POST → decode the request → call `api.KV` → encode the response, or the error with `Code.HTTPStatus()`. No business logic.
- An unknown `/v1/<Method>` returns `UNIMPLEMENTED` (501), and a non-POST request returns 405 with `INVALID_ARGUMENT`.
- Errors that aren't `*api.Error` become `INTERNAL`, without leaking internal details to the client.
- Request bodies are capped at `maxRequestBytes` (largest valid request plus JSON overhead) and unknown JSON fields are rejected.
- Servers take a `net.Listener` from the caller (tests use port 0) and shut down gracefully when their `context` is cancelled.
