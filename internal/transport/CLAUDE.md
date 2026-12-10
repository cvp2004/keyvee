# internal/transport/

**Responsibility:** networking. Serves client RPCs (`POST /v1/<Method>`) over HTTP, carries Raft messages between nodes, and forwards client requests from a follower to the leader.
**Status:** ✅ client RPC handlers, peer messaging, forwarding (`ReadIndex`, `Put`, `Delete`), graceful `Serve`.
**May import:** `api`, `internal/raft` (message types only) + standard library.
**Spec:** `docs/api.md` §2 (client RPCs). Peer messages are internal and unversioned beyond `PeerPath` and `SnapshotPath`.

## Files

| File | Contents |
|---|---|
| `http.go` | `NewHandler`: one generic `rpc` adapter per `api.KV` method, plus the peer route; error encoding |
| `peer.go` | `Peers` (a `raft.Sender`): one queue and sender goroutine per peer, batched JSON POSTs to `PeerPath`; `peerHandler` |
| `snapshot.go` | `SnapshotPath`: `InstallSnapshot` as a binary header plus the raw snapshot bytes; `snapshotHandler` |
| `forward.go` | `Leader` (served at `/raft/v1/ReadIndex`, `/Put`, `/Delete`) and `Forwarder`, the follower's client for them |
| `serve.go` | `Serve(ctx, listener, handler)`: runs an `http.Server`, shuts down when `ctx` ends |

## Rules

- **Handlers depend on interfaces (`api.KV`, `Stepper`, `Leader`), never on `internal/server`** (that would be an import cycle).
- **Forwarding endpoints never forward again.** `Leader` answers only on the leader (else `NOT_LEADER`), so a client request takes at most one extra hop. `Forwarder` errors are always `*api.Error`; an unreachable leader is `UNAVAILABLE`.
- A client RPC handler does exactly this: check the method is POST → decode the request → call `api.KV` → encode the response, or the error with `Code.HTTPStatus()`. No business logic.
- An unknown `/v1/<Method>` returns `UNIMPLEMENTED` (501), and a non-POST request returns 405 with `INVALID_ARGUMENT`.
- Errors that aren't `*api.Error` become `INTERNAL`, without leaking internal details to the client.
- Request bodies are capped at `maxRequestBytes` (largest valid request plus JSON overhead) and unknown JSON fields are rejected.
- **`Peers.Send` never blocks.** A full queue or a failed POST drops messages; Raft's retries cover it. One slow peer must not delay the others.
- Messages to one peer are sent in order (one goroutine per peer), even across `PeerPath` and `SnapshotPath`. Raft doesn't need this for safety, but it avoids needless rejections.
- **A snapshot is never JSON-encoded or copied to be sent:** it streams after its header. The header carries exactly the fields `InstallSnapshot` uses; a new one needs a new `installSnapshotVersion`.
- Servers take a `net.Listener` from the caller (tests use port 0) and shut down gracefully when their `context` is cancelled.
