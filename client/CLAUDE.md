# client/

**Responsibility:** the public Go client for a keyvee cluster. Hides the wire format and cluster details from callers.
**Status:** ✅ Egg stage: `Get`/`Put`/`Delete` against the first endpoint.
**May import:** `api` + standard library. **Never `internal/`.**
**Spec:** `docs/api.md` §3.

## Files

| File | Contents |
|---|---|
| `client.go` | `Client`, `New`, `Get`/`Put`/`Delete` |
| `errors.go` | The `Err*` sentinels and `kindError`, which tags a cause with one of them |
| `call.go` | `call`/`post`: encode, POST to `api.Path(method)`, decode, map error codes |

## Rules

- **Public API:** treat exported names and signatures as stable. Prefer adding over changing.
- Every network method takes `ctx context.Context` first and returns `error` last.
- **Map wire errors to the `Err*` sentinels** with `withKind(ErrXxx, apiErr)`, so callers use `errors.Is` and can still reach the `*api.Error` with `errors.As`. The message is the server's, printed once.
- Validate input with `api.ValidateKey` / `api.ValidateValue` before sending.
- **Cluster details stay inside:** endpoint selection, following `NOT_LEADER` leader hints, backing off on `UNAVAILABLE` and (stage 4) `client_id`/`seq` are never exposed to callers.
- `*Client` must be safe for concurrent use. Document any field that changes after `New` with its lock.
