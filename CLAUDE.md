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
golangci-lint run ./...      # lint + format; rules in .golangci.yml; must report 0 issues
bash scripts/check-todos.sh  # TODO format (§2.4)
go test ./...
go build ./...
```

Install the linter with the same version CI uses: `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`.

`go test -race` needs a 64-bit C compiler. This machine only has 32-bit MinGW, so the race detector runs in CI only. Never claim code is race-free from a local run.

## Hard rules

1. **Follow `docs/CODE_STANDARDS.md`.** Run its §9 checklist before calling work done.
2. **Imports must match `docs/ARCHITECTURE.md` §2.** `depguard` in `.golangci.yml` enforces this. A new edge in the dependency graph needs the owner's approval, and then changes both files together.
3. **Never weaken the lint config or add `//nolint` to get a check passing.** Fix the code. If a rule is genuinely wrong for a case, ask the owner; an approved `//nolint` names the linter and gives the reason.
4. **Standard library only.** No new dependency without explicit approval.
5. **Wire contract:** any change to `api/` updates `docs/api.md` in the same change. Breaking changes go to `/v2`.
6. **Stay on the current roadmap stage** (README "Evolution" table). Don't build ahead, e.g. no Raft code during the Egg stage, without asking.
7. **Docs are part of the change.** If a package's responsibility, imports, invariants or status changes, update its `CLAUDE.md` and `docs/ARCHITECTURE.md` in the same change. Stale docs count as bugs.
8. **Don't commit or push** unless asked.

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
| `docs/*.md` (others), `docs/how-it-works/`, `docs/user-guide/` | The public GitHub Pages site: narrative explanations, recovery scenarios, decisions. Explains and links; the reference docs above stay canonical. Link between pages with `.md` paths. | Humans |

Write AI docs the same way as code comments: precise, concise, unambiguous, minimal. Use tables and bullets, not prose. No history ("we changed X"): git has it.
