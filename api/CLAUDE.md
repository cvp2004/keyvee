# api/

**Responsibility:** the client–server wire contract. Types and constants only, no behaviour beyond validation.
**Status:** ✅ `Get`, `Put`, `Delete`, `Status`; `Session` (`client_id`, `seq`, `first_pending`) on writes.
**May import:** standard library only.
**Spec:** `docs/api.md` is the source of truth. Code and spec change together.

## Files

| File | Contents |
|---|---|
| `kv.go` | `KV` service interface, method names and paths, request/response structs, size limits, `ValidateKey`/`ValidateValue` |
| `errors.go` | `Code` constants, `Code.HTTPStatus`, `Error` (both a Go error and the JSON error body), `ErrorResponse` envelope |

## Rules

- **Everything here is wire-visible.** Renaming a JSON tag, path, method name or error code is a breaking change: it needs `/v2`.
- **Adding an RPC** takes all of: a `MethodXxx` constant, `XxxRequest` and `XxxResponse` structs (the response is a struct even when empty), a method on `KV`, and a row in `docs/api.md`.
- **New fields** must be optional (a zero value means "absent") so old clients keep working.
- JSON tags are `snake_case`. `[]byte` fields are base64 on the wire (`encoding/json` default).
- `Validate*` functions return `error` and `return nil` on success, never a nil `*Error` (typed-nil gotcha).
