# CLAUDE.md

keyvee: a distributed, linearizable key-value store on a from-scratch Raft, in Go. It's a learning project, and the owner is new to Go: explain Go idioms **in your replies**, not in code comments.

## Read before changing code

| Doc | When |
|---|---|
| `docs/CODE_STANDARDS.md` | Every change. Naming, comments, clean code, SOLID, errors, concurrency, tests, review checklist. |
| `docs/ARCHITECTURE.md` | Every change. Components, the allowed-imports table, invariants. |
| `docs/api.md` | Any change to `api/`, `client/`, `internal/transport/` or `cmd/keyvee/`. |
| `<dir>/CLAUDE.md` | Before editing anything in that directory. |

## Commands

```
gofmt -l .        # must print nothing
go vet ./...
go test ./...
go build ./...
```

`go test -race` needs a 64-bit C compiler. This machine only has 32-bit MinGW, so the race detector runs in CI only. Never claim code is race-free from a local run.

## Hard rules

1. **Follow `docs/CODE_STANDARDS.md`.** Run its §9 checklist before calling work done.
2. **Imports must match `docs/ARCHITECTURE.md` §2.** A new edge in the dependency graph needs the owner's approval.
3. **Standard library only.** No new dependency without explicit approval.
4. **Wire contract:** any change to `api/` updates `docs/api.md` in the same change. Breaking changes go to `/v2`.
5. **Stay on the current roadmap stage** (README "Evolution" table). Don't build ahead, e.g. no Raft code during the Egg stage, without asking.
6. **Docs are part of the change.** If a package's responsibility, imports, invariants or status changes, update its `CLAUDE.md` and `docs/ARCHITECTURE.md` in the same change. Stale docs count as bugs.
7. **Don't commit or push** unless asked.

## Documentation system

Each fact lives in exactly one place. Link to it instead of copying it.

| File | Holds | Audience |
|---|---|---|
| `doc.go` | Package comment: what the package is (1–4 lines) | `go doc`, humans |
| Doc comments | The contract of each exported identifier | Humans, reviewers |
| `<dir>/CLAUDE.md` | Working rules for the directory: responsibility, imports, invariants, status, pitfalls. **≤ 40 lines.** | AI and humans |
| `<dir>/ARCHITECTURE.md` | Internal design of a package, **only** once it outgrows `doc.go` + `CLAUDE.md` (expected for `raft`, `storage`). Link it from that `CLAUDE.md`. | AI and humans |
| `docs/ARCHITECTURE.md` | The system as a whole | Everyone |
| `docs/api.md` | Client–server wire contract | Everyone |
| `docs/CODE_STANDARDS.md` | How code is written | Everyone |

Write AI docs the same way as code comments: precise, concise, unambiguous, minimal. Use tables and bullets, not prose. No history ("we changed X"): git has it.
