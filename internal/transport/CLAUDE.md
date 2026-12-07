# internal/transport/

**Responsibility:** networking. Serves client RPCs (`POST /v1/<Method>`) over HTTP, and (stage 1+) carries Raft peer RPCs between nodes.
**Status:** ⬜ not started (Egg stage: client RPC handlers).
**May import:** `api`, `internal/raft` (message types only) + standard library.
**Spec:** `docs/api.md` §2.

## Rules

- **Handlers depend on the `api.KV` interface, never on `internal/server`** (that would be an import cycle).
- A handler does exactly this: check the method is POST → decode the request → call `api.KV` → encode the response, or the error with `Code.HTTPStatus()`. No business logic.
- An unknown `/v1/<Method>` returns `UNIMPLEMENTED` (501), and a non-POST request returns 405 with `INVALID_ARGUMENT`.
- Errors that aren't `*api.Error` become `INTERNAL`, without leaking internal details to the client.
- Reject request bodies larger than `api.MaxKeyLen + api.MaxValueLen` plus JSON overhead before decoding.
- Servers take their listen address from config and shut down gracefully when their `context` is cancelled.
