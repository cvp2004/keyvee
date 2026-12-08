# client/

**Responsibility:** the public Go client for a keyvee cluster. Hides the wire format and cluster details from callers.
**Status:** ✅ `Get`/`Put`/`Delete`; finds the leader, follows `NOT_LEADER` hints, retries with back-off; exactly-once writes.
**May import:** `api` + standard library. **Never `internal/`.**
**Spec:** `docs/api.md` §3.

## Files

| File | Contents |
|---|---|
| `client.go` | `Client`, `New`, `Get`/`Put`/`Delete` |
| `errors.go` | The `Err*` sentinels and `kindError`, which tags a cause with one of them |
| `session.go` | `client_id` and `seq` for exactly-once writes: `begin`/`finish` track the pending seqs |
| `call.go` | `call` (the retry loop), `post` (one HTTP attempt), `decodeError` |
| `endpoints.go` | Which node to try next: the known leader, else round-robin |

## Rules

- **Public API:** treat exported names and signatures as stable. Prefer adding over changing.
- Every network method takes `ctx context.Context` first and returns `error` last.
- **Map wire errors to the `Err*` sentinels** with `withKind(ErrXxx, apiErr)`, so callers use `errors.Is` and can still reach the `*api.Error` with `errors.As`. The message is the server's, printed once.
- Validate input with `api.ValidateKey` / `api.ValidateValue` before sending.
- **Cluster details stay inside:** endpoint selection, following `NOT_LEADER` leader hints, backing off on `UNAVAILABLE` and (stage 4) `client_id`/`seq` are never exposed to callers.
- `*Client` must be safe for concurrent use. Document any field that changes after `New` with its lock.

## Retry policy (`call`)

| Answer | Action |
|---|---|
| Success, `NOT_FOUND`, `INVALID_ARGUMENT`, `INTERNAL` | Return it: these are definite |
| `NOT_LEADER` with a new leader address | Remember it; retry there at once |
| `UNAVAILABLE`, connection error, attempt timeout (1s) | Forget that leader; back off (20ms doubling to 1s); try the next node |
| Caller's `ctx` ends | Return `ErrTimeout` wrapping the last error |
