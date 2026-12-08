---
title: Code standards
parent: Reference
nav_order: 3
permalink: /reference/code-standards/
---

# Code Standards

Mandatory for every change, whether written by a human or an AI. The goal is code that a reviewer can read top to bottom without having to ask what something means.

**Priority when rules conflict:** correct → clear → simple → fast.

---

## 1. Naming

Names carry most of the documentation. A good name removes the need for a comment.

| Rule | Good | Bad |
|---|---|---|
| Packages: short, lowercase, singular, no grab-bags | `kv`, `raft`, `storage` | `utils`, `common`, `helpers`, `models` |
| Don't repeat the package name | `kv.Store`, `raft.Node` | `kv.KVStore`, `raft.RaftNode` |
| Types are nouns; functions and methods are verbs | `Store`, `AppendEntries`, `startElection` | `Storing`, `ElectionStuff` |
| Getters have no `Get` prefix | `n.Term()`, `n.Leader()` | `n.GetTerm()` |
| Booleans read as true/false statements | `isLeader`, `hasQuorum`, `ok` | `leader`, `flag`, `check` |
| Initialisms keep one case | `ClientID`, `URL`, `HTTPStatus` | `ClientId`, `Url`, `HttpStatus` |
| Name length grows with scope | `i` in a 3-line loop; `electionTimeout` on a struct | `x` as a field; `indexOfTheCurrentEntryBeingApplied` |
| Durations use `time.Duration`, not unit-suffixed ints | `timeout time.Duration` | `timeoutMs int` |
| Errors: `ErrXxx` for sentinel values, `XxxError` for error types | `ErrNotFound`, `*api.Error` | `NotFoundErr`, `ErrorNotFound` |
| One-method interfaces end in `-er` where natural | `Applier`, `Sender` | `IApply`, `ApplyInterface` |
| Receivers: 1–2 letters, the same on every method | `func (s *Store)` | `func (this *Store)`, `self` |
| Constants use MixedCaps | `MaxKeyLen` | `MAX_KEY_LEN` |

**Use domain terms exactly as the Raft paper does:** `term`, `index`, `commitIndex`, `lastApplied`, `nextIndex`, `matchIndex`, `votedFor`, `AppendEntries`, `RequestVote`. Don't invent synonyms like `epoch`, `generation` or `sequenceNo` for these.

---

## 2. Comments and doc comments

### 2.1 What must be documented

| Item | Requirement |
|---|---|
| Package | One package comment: in `doc.go`, or in `main.go` for commands (`package main`). 1–4 lines: what the package is responsible for (commands: how to invoke them). |
| Exported identifier | **Always** a doc comment. |
| Unexported identifier | Only when the name and signature don't fully explain it. |
| Struct field | Only when the meaning, units, valid range or guarding lock isn't obvious. |
| Inline (inside a function body) | Only to explain *why*. Never *what*. |

### 2.2 How to write a doc comment

1. **Start with the identifier's name**, then a verb, in the present tense: `// Get returns ...`
2. **Describe the contract, not the implementation:** what goes in, what comes out, which errors are returned, side effects, and whether it's safe to call from several goroutines (when it matters).
3. **Be concrete:** name the exact errors, units and limits. `returns ErrNotFound if key is absent` beats `handles missing keys`.
4. **Length budget:** usually 1–2 lines, at most 5. If you need more, the design belongs in `doc.go`, the package `CLAUDE.md` or `docs/ARCHITECTURE.md`.

```go
// Good
// Get returns the value stored under key, or ErrNotFound if there is none.
func (s *Store) Get(key string) ([]byte, error)

// Bad: restates the signature, vague, describes the implementation
// Get is a function that gets the value. It takes a key string and looks it up
// in the map using a lock and handles the case where it is missing.
```

### 2.3 Inline comments

Allowed, at most 1–2 lines each:
- **Why** a non-obvious choice was made: `// Reset the timer before replying so a slow reply can't cause an election.`
- **Invariants and preconditions:** `// Caller must hold n.mu.`
- **Paper references:** `// §5.3: reject if the log doesn't contain prevLogIndex at prevLogTerm.`
- **Lock ownership on fields:** `votedFor string // guarded by mu`
- **Gotchas:** `// Return nil explicitly: a nil *Error is a non-nil error interface.`

Forbidden:
- Restating the code: `i++ // increment i`
- Commented-out code: delete it, git keeps history
- History or changelogs: `// changed to use X`, `// fixed bug from yesterday`
- Author names, dates, decorative banners, `// ---- helpers ----` dividers
- Vague or filler words: *handles, processes, manages, stuff, etc., simply, just, basically*
- Hedging: *should probably, might, I think*

### 2.4 TODOs

Format: `// TODO(<stage>): <concrete action>`, where `<stage>` is a roadmap stage (`egg`, `stage-1`, ..., `stretch`).

```go
// TODO(stage-4): attach client_id and seq for deduplication.
```

A TODO without a stage or a concrete action is not allowed. Finish the work or remove the TODO.

---

## 3. Functions and types (clean code)

- **One job per function.** If the name needs "and", split it. Aim for ≤ 40 lines; the lint limit is 60 lines / 40 statements (tests exempt), with cognitive complexity ≤ 15.
- **Guard clauses first:** handle errors and edge cases early and return, so the main logic isn't nested. Avoid nesting deeper than 3 levels.
- **≤ 4 parameters.** Beyond that, take a config or options struct.
- **No boolean flag parameters** that switch behaviour: `Write(data, true)` is unreadable, so write two functions or use a named type.
- **No naked returns** (bare `return` with named results) except in trivial functions.
- **Constructors** are named `NewXxx` and return a ready-to-use value. Make the zero value usable where practical.
- **No mutable package-level state and no `init()` side effects.** Pass dependencies explicitly.
- **Magic numbers become named constants** with units in the type or the name.
- **Order within a file:** types → constructor → exported methods → unexported helpers.
- **One concept per file.** File names are lowercase with underscores only for `_test.go`: `store.go`, `store_test.go`.

---

## 4. SOLID, applied to Go

| Principle | How it applies here |
|---|---|
| **Single responsibility** | Each package has exactly one responsibility, listed in `docs/ARCHITECTURE.md`. A type has one reason to change. |
| **Open/closed** | Extend by adding, not by editing branches: a new CLI command is a new entry in the `commands` table; a new RPC is a new method plus a request/response pair. |
| **Liskov substitution** | Every implementation of an interface, test fakes included, honours the interface's documented contract (same errors, same edge cases). |
| **Interface segregation** | Interfaces are small and **declared by the consumer** (e.g. `kv` in `cmd/keyvee`), not by the implementer. |
| **Dependency inversion** | Core packages (`raft`, `kv`, `storage`) depend on interfaces they declare themselves. `internal/server` is the only place that builds concrete types and connects them. |

**Don't over-apply them.** Accept interfaces, return concrete structs. Don't create an interface with a single implementation "just in case". Add it when a second implementation, such as a test fake, actually needs it.

---

## 5. Errors

- Return errors; don't log *and* return them. Each error is handled exactly once.
- Add context when passing an error up: `fmt.Errorf("open wal %s: %w", path, err)`. Use `%w` so callers can still check the original with `errors.Is`.
- Error strings are lowercase, without trailing punctuation, and without "failed to" prefixes (the chain already reads as a failure).
- Use sentinel `ErrXxx` values for conditions callers branch on, and typed errors when callers need extra fields (e.g. `*api.Error.Leader`).
- `panic` only for programmer errors (impossible states), never for I/O, network or input errors.
- **Typed-nil gotcha:** a function returning `error` must `return nil`, never a nil `*SomeError`.

---

## 6. Concurrency

- Every goroutine has an owner, and a way to stop it, usually a `context.Context`. Nothing is started that can't be stopped.
- Document which mutex guards which fields (`// guarded by mu`), and the lock order if more than one lock is ever held at once.
- Never hold a lock during network or disk I/O, or while sending on a channel that might block.
- The goroutine that sends on a channel is the one that closes it.
- Synchronize with channels, `sync.WaitGroup` or conditions, **never with `time.Sleep`** (in tests too).
- CI runs `go test -race`. Code that races is a bug, even if tests pass.

---

## 7. Tests

- Test files sit next to the code (`store_test.go`) and test **behaviour through the public API**, not internals.
- Use table-driven tests (`[]struct{name ...}` + `t.Run`) when several cases share one shape.
- Test names say what's being checked: `TestGetMissingKeyReturnsErrNotFound`.
- Use hand-written fakes that honour the real contract instead of mocking frameworks.
- Failure messages show actual vs expected: `t.Fatalf("Get(%q) = %q, want %q", k, got, want)`.
- Helpers call `t.Helper()`. Tests are deterministic: no real sleeps, no dependence on map iteration order.

---

## 8. Formatting and dependencies

- `gofmt` output is the only accepted style. Imports are grouped as: standard library, a blank line, then this module.
- **Standard library only.** A new third-party dependency needs the owner's explicit approval and a note in `docs/ARCHITECTURE.md`. Development tools that aren't imported (e.g. `golangci-lint`) are exempt but pinned to one version.

---

## 9. Review checklist

A change is ready when every box is ticked:

- [ ] `golangci-lint run ./...` reports 0 issues; `bash scripts/check-todos.sh` and `go test ./...` pass
- [ ] New behaviour has tests; bug fixes have a test that fails without the fix
- [ ] Every exported identifier has a doc comment that starts with its name and states the contract
- [ ] No comment restates code; no commented-out code; TODOs use `TODO(<stage>)`
- [ ] Names follow §1; Raft terms match the paper
- [ ] Imports respect the dependency rules in `docs/ARCHITECTURE.md`
- [ ] Every goroutine can be stopped; shared fields document their lock
- [ ] Errors are wrapped with context and handled once
- [ ] Docs updated in the same change if a package's responsibility, boundaries, invariants or the wire contract changed

---

## 10. What is enforced automatically

`golangci-lint run ./...` (config: `.golangci.yml`) and `scripts/check-todos.sh` run in CI. Everything not listed here is the reviewer's job.

| Rule | Checked by |
|---|---|
| §1 Naming: initialisms, receivers, error names, getters, stutter, unit-suffixed durations, shadowed builtins/imports | `revive`, `staticcheck`, `predeclared` |
| §2 Doc comment on every exported identifier, starting with its name; package comment present | `revive` (`exported`, `package-comments`) |
| §2 Comments are full sentences: capitalized, ending in a period | `godot` |
| §2 Spelling, repeated words | `misspell`, `dupword` |
| §2.4 TODO format | `scripts/check-todos.sh` |
| §3 Function length, complexity, nesting ≤ 3, ≤ 4 parameters, ≤ 3 results, no boolean flag parameters, no naked returns, early returns | `funlen`, `gocognit`, `revive`, `nakedret` |
| §3 `os.Exit` only in `main` | `revive` (`deep-exit`) |
| §5 `errors.Is`/`errors.As` and `%w` instead of `==` and `%v` | `errorlint` |
| §5 Unchecked errors | `errcheck` |
| §6 Common concurrency mistakes (copied WaitGroups, non-atomic use) | `revive`, `govet` |
| §7 No `time.Sleep` in tests; test helpers call `t.Helper()` | `forbidigo`, `thelper` |
| §8 Formatting and import grouping | `gofmt`, `goimports` |
| §8 / Architecture §2 Allowed imports per package; no third-party imports | `depguard` |
| Libraries don't print to stdout | `forbidigo` |
| `//nolint` must name the linter and give a reason | `nolintlint` |

Not automated (review only): whether a comment explains *why*, comment length and precision, SOLID design, lock documentation, goroutine shutdown.
