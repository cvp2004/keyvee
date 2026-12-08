# internal/transport/

**Responsibility:** networking. Serves client RPCs (`POST /v1/<Method>`) over HTTP, and carries Raft messages between nodes.
**Status:** ✅ client RPC handlers, peer messaging, graceful `Serve`.
**May import:** `api`, `internal/raft` (message types only) + standard library.
**Spec:** `docs/api.md` §2 (client RPCs). Peer messages are internal and unversioned beyond `PeerPath`.

## Files

| File | Contents |
|---|---|
| `http.go` | `NewHandler`: one generic `rpc` adapter per `api.KV` method, plus the peer route; error encoding |
| `peer.go` | `Peers` (a `raft.Sender`): one queue and sender goroutine per peer, batched POSTs to `PeerPath`; `peerHandler` |
| `serve.go` | `Serve(ctx, listener, handler)`: runs an `http.Server`, shuts down when `ctx` ends |

## Rules

- **Handlers depend on interfaces (`api.KV`, `Stepper`), never on `internal/server`** (that would be an import cycle).
- A client RPC handler does exactly this: check the method is POST → decode the request → call `api.KV` → encode the response, or the error with `Code.HTTPStatus()`. No business logic.
- An unknown `/v1/<Method>` returns `UNIMPLEMENTED` (501), and a non-POST request returns 405 with `INVALID_ARGUMENT`.
- Errors that aren't `*api.Error` become `INTERNAL`, without leaking internal details to the client.
- Request bodies are capped at `maxRequestBytes` (largest valid request plus JSON overhead) and unknown JSON fields are rejected.
- **`Peers.Send` never blocks.** A full queue or a failed POST drops messages; Raft's retries cover it. One slow peer must not delay the others.
- Messages to one peer are sent in order (one goroutine per peer). Raft doesn't need this for safety, but it avoids needless rejections.
- Servers take a `net.Listener` from the caller (tests use port 0) and shut down gracefully when their `context` is cancelled.
