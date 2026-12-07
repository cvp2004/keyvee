# client/

**Responsibility:** the public Go client for a keyvee cluster. Hides the wire format and cluster details from callers.
**Status:** 🧩 API defined; `Get`/`Put`/`Delete` are stubs returning `errNotImplemented`.
**May import:** `api` + standard library. **Never `internal/`.**
**Spec:** `docs/api.md` §3.

## Rules

- **Public API:** treat exported names and signatures as stable. Prefer adding over changing.
- Every network method takes `ctx context.Context` first and returns `error` last.
- **Map wire errors to the `Err*` sentinels** so callers use `errors.Is`. Wrap them with context, but don't return a raw `*api.Error` unless the caller needs its fields (e.g. `Leader`).
- Validate input with `api.ValidateKey` / `api.ValidateValue` before sending.
- **Cluster details stay inside:** endpoint selection, following `NOT_LEADER` leader hints, backing off on `UNAVAILABLE` and (stage 4) `client_id`/`seq` are never exposed to callers.
- `*Client` must be safe for concurrent use. Document any field that changes after `New` with its lock.

## Planned shape

One unexported helper sends every RPC: `call(ctx, method, req, resp any) error`, which encodes, POSTs to `api.Path(method)`, decodes, and maps errors. `Get`/`Put`/`Delete` stay thin wrappers around it.
