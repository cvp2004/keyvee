---
title: API
parent: Reference
nav_order: 1
permalink: /reference/api/
---

# API: Data Model and Wire Format

| | |
|---|---|
| **Status** | Accepted |
| **Date** | 2026-12-06 |
| **Applies to** | `api/`, `client/`, `internal/transport/`, `cmd/keyvee/` |

This document defines everything user-facing: what keys and values are, what goes over the network, and the Go client API. Internal node-to-node Raft RPCs are **not** covered here; they live in `internal/raft`.

---

## 1. Data model

| | Type | Limit | Notes |
|---|---|---|---|
| **Key** | `string` | 1 KiB, non-empty, valid UTF-8 | Readable, CLI-friendly, works as a Go map key |
| **Value** | `[]byte` | 1 MiB | Opaque: the store never interprets the contents |

The model is a flat key → bytes map with no schema, types, nesting or TTLs.

### Planned extensions

| Stage | Addition | Purpose |
|---|---|---|
| Stretch | Per-key `version` | Enables compare-and-swap |

---

## 2. Wire format: RPC-style JSON over HTTP

The HTTP API is an internal contract between `client/` and the server. Nobody calls it directly, so it is **RPC-style** rather than REST: every operation is a `POST` to `/v1/<Method>`, with a JSON request body and a JSON response body.

- Method: always `POST`. Anything else gets `405`.
- `Content-Type: application/json` for requests and responses.
- All parameters, including the key, travel **in the body**. Nothing goes in the URL path, query string or custom headers.
- `[]byte` values are base64-encoded in JSON (the default `encoding/json` behaviour).

### Operations

| Endpoint | Request body | Success response |
|---|---|---|
| `POST /v1/Get` | `{"key": "x"}` | `200` `{"value": "NQ=="}` |
| `POST /v1/Put` | `{"key": "x", "value": "NQ=="}` | `200` `{}` |
| `POST /v1/Delete` | `{"key": "x"}` | `200` `{}` |
| `POST /v1/Status` | `{}` | `200` `{"id":"n1","role":"leader","term":3,"leader":"localhost:7001","commit_index":42,"applied_index":42,"last_index":42}` |

- `Delete` of a missing key succeeds: deletes are idempotent.
- **Any node answers `Get`, `Put` and `Delete`.** A follower forwards writes to the leader and serves reads from its own copy after the leader confirms the read index (linearizable, like a read on the leader). `NOT_LEADER` is reserved for a node that can't do this; current servers don't send it on `/v1/`, and clients must still handle it.
- `Status` is answered by **any** node with its own view (no leader needed). It is for operators (`keyvee status`), not for reading data.
- Every success response is a JSON object, even if empty, so new response fields can be added later without breaking clients.
- Adding an operation means adding a new `/v1/<Method>` with its own request/response structs in `api/`.

### Errors

Errors use **non-2xx HTTP status codes** plus one JSON body shape:

```json
{
  "error": {
    "code": "NOT_LEADER",
    "message": "this node is not the leader",
    "leader": "localhost:7002"
  }
}
```

`leader` is present only for `NOT_LEADER`, and only when the node knows who the leader is.

| Code | HTTP | Meaning | Client should |
|---|---|---|---|
| `INVALID_ARGUMENT` | 400 | Empty/oversized/invalid key, oversized value, malformed body | Fix the request; don't retry |
| `NOT_FOUND` | 404 | Key does not exist (`Get` only) | Treat as absent |
| `NOT_LEADER` | 421 | This node can't serve the request (not sent by current servers; see Operations above) | Retry against `leader`, or another node |
| `UNAVAILABLE` | 503 | No leader / no quorum / shutting down | Back off and retry |
| `INTERNAL` | 500 | Bug or unexpected failure | Report it; retry is unsafe to assume |
| `UNIMPLEMENTED` | 501 | Unknown `/v1/<Method>` | Client/server version mismatch: don't retry |

A request with a method other than `POST` gets `405` with code `INVALID_ARGUMENT`.

### 2.1 Sessions: exactly-once writes

A client can retry a write whose reply was lost. Without help, the retry would apply twice: `Put x=1` (reply lost), `Put x=2`, then the retried `Put x=1` silently undoes `x=2`. `Put` and `Delete` therefore take three optional fields:

| Field | Meaning |
|---|---|
| `client_id` | Random ID the client picks once (the Go client uses 16 random bytes in hex). Up to 64 bytes. |
| `seq` | Numbers the client's writes from 1. **A retry reuses its `seq`.** |
| `first_pending` | The lowest `seq` the client is still waiting on. Must be ≤ `seq`. |

```
{"key":"x","value":"MQ==","client_id":"9f2c…","seq":7,"first_pending":6}
```

The server applies each `(client_id, seq)` at most once and answers a duplicate with plain success. It keeps the `seq`s it has applied for each client and forgets those below `first_pending`. A set, rather than just the highest `seq`, keeps concurrent writes from one client correct when they commit out of order. A write without `client_id` is applied every time it arrives (fine for `curl`).

This follows §6.3 of the Raft dissertation. Session state lives in the replicated state machine and in its snapshots, so every node agrees on what was a duplicate.

**Limit:** sessions are never expired, so a server keeps one small record per client ID it has seen. Expiring them needs a deterministic clock in the log; that's a stretch goal.

### Example

```
$ curl -d '{"key":"x","value":"NQ=="}' localhost:7001/v1/Put
{}
$ curl -d '{"key":"x"}' localhost:7001/v1/Get
{"value":"NQ=="}
```

`curl -d` sends a `POST` automatically. `NQ==` is base64 for `5`.

---

## 3. Go client API (`client/`)

```go
c, err := client.New([]string{"localhost:7001", "localhost:7002", "localhost:7003"})

err      = c.Put(ctx, "x", []byte("5"))
val, err := c.Get(ctx, "x")
err      = c.Delete(ctx, "x")
nodes    := c.Status(ctx)          // []client.NodeStatus, one per endpoint

if errors.Is(err, client.ErrNotFound) { ... }
```

Conventions:

- **`ctx context.Context` is the first parameter** of every call, for timeouts and cancellation.
- **`error` is the last return value.** Callers match error kinds with `errors.Is`:
  `ErrNotFound`, `ErrInvalidArgument`, `ErrUnavailable`, `ErrTimeout`.
- **Cluster details stay hidden.** Trying other nodes, following `leader` hints, backing off on `UNAVAILABLE`, and attaching `client_id`/`seq` all happen inside the client.
- **Writes are exactly-once,** even when the client retries them (§2.1). `Get` is linearizable: it reflects every write that completed before it started.

---

## 4. Where it lives in the code

```
api/                KV service interface (implemented by the server) + Go structs with json tags:
                    GetRequest/GetResponse, PutRequest/PutResponse,
                    DeleteRequest/DeleteResponse, Error, error codes
client/             one generic "call" helper: encode request, POST to /v1/<Method>,
                    decode response or map error code → Go error
internal/transport/ one handler per method: decode request, call the server, encode response
cmd/keyvee/         CLI: parses args, calls client/, prints results
```

Both client and server use the types in `api/`, so the two sides can't drift apart.

---

## 5. Alternatives considered

**REST-style (`GET`/`PUT`/`DELETE /v1/kv/{key}`).** Rejected. REST's benefits (method semantics, caching, browsable URLs) only help third-party HTTP consumers, and we have none. It also has costs:
- keys must be URL-escaped and matched with a path wildcard;
- request metadata (stage-4 `client_id`/`seq`) would be split between bodies, headers and query strings;
- new operations (e.g. compare-and-swap) don't map cleanly onto HTTP methods.

Retry safety doesn't come from HTTP verbs here: our own client decides when to retry, and stage-4 deduplication makes every operation safe to retry. RPC-style also matches the internal Raft RPCs (`RequestVote`, `AppendEntries`), so the whole system follows one pattern.

**Always `200`, errors only in the body.** Rejected. Non-2xx statuses let you spot failures without parsing the body, and they work with `curl -f`.

**gRPC + Protobuf.** Rejected *for now*. It's faster and the `.proto` file is a strong typed contract, but it needs `protoc`, code-generation plugins and generated code, and it's harder to debug. That's too much extra tooling while still learning Go. The RPC-style shape chosen here maps one-to-one onto gRPC services, so **switching later is cheap**: only `api/`, `client/` and `internal/transport/` would change.

**String values.** Rejected. `[]byte` is strictly more general, costs one base64 step in JSON, and matches what the storage layer and the Raft log carry anyway.

---

## 6. Consequences

- Only the Go standard library is needed (`net/http`, `encoding/json`).
- Every operation can be exercised with `curl -d` during development.
- Values carry about 33% base64 overhead on the wire. That's acceptable at our scale.
- Endpoint names, JSON field names, HTTP status codes and error codes are part of the client–server contract. Breaking changes require `/v2`.

---

## Changelog

- **2026-12-09:** followers answer `Get`, `Put` and `Delete` themselves (forwarding writes, follower reads) instead of replying `NOT_LEADER`. Compatible: clients already handled both.
- **2026-12-08:** added `POST /v1/Status` and `Client.Status`.
- **2026-12-08:** added optional session fields `client_id`, `seq`, `first_pending` to `Put` and `Delete` (§2.1). Compatible: old clients omit them.
- **2026-12-06:** switched from REST-style endpoints to RPC-style `POST /v1/<Method>`; added `UNIMPLEMENTED` (501).
- **2026-12-06:** initial decision.
