---
title: How this was built
nav_order: 9
permalink: /process/
---

# How this was built
{: .no_toc }

keyvee was written by an AI assistant, Claude, working under the supervision of the project's owner. This page explains how that worked, because it's part of what the project demonstrates.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

---

## Who did what

| The owner | The AI |
|---|---|
| Chose the project and its goal: learn distributed systems and Go | Proposed designs and alternatives, with trade-offs |
| Set the scope and the order of the stages | Wrote the code, tests and documentation |
| Made the calls on the API shape, tooling, standards and process | Explained Go idioms and design choices along the way |
| Reviewed and steered: asked "why not X?", rejected and redirected | Ran the tests and linter, debugged failures, reported results, including the unflattering ones |

The [decision log](decisions.md) records the outcome of that back-and-forth. For example, the API started out REST-style and was switched to POST-only RPC endpoints in review, because nothing but the Go client ever calls it.

## Guardrails

An AI writes code quickly. The guardrails exist so that "quickly" doesn't mean "carelessly":

| Guardrail | What it enforces |
|---|---|
| `docs/CODE_STANDARDS.md` | Naming, comment rules (explain *why*, not *what*), small functions, SOLID, error handling, concurrency rules, test rules, a review checklist |
| `CLAUDE.md` in every package | That package's responsibility, allowed imports, invariants and pitfalls, kept under 40 lines and read before any edit in that directory |
| Hard rules in the root `CLAUDE.md` | Never weaken the linter or add `//nolint` to pass a check; no new dependencies; stay on the current stage; docs change together with the code; don't commit or push unless asked |
| `golangci-lint` | Mechanical enforcement: complexity, sizes, doc comments, no sleeps in tests, and the **package dependency graph**, so an import that breaks the architecture fails the build |
| CI | Lint, TODO format, build, and race-enabled tests on every push |

The rule against weakening the linter mattered more than once. When a check failed, the fix was always to change the code: for example, splitting a helper so it took four parameters instead of five, or rewording a comment so it read as a full sentence.

## How a change was made

1. Read the package's `CLAUDE.md` and the architecture doc.
2. Write the code and its tests together.
3. Run `golangci-lint run ./...` (0 issues), `go test ./...`, and the TODO check; for anything timing-related, also run the tests repeatedly.
4. Update the docs the change affects: package `CLAUDE.md`, architecture, API reference.
5. Commit as one atomic Conventional Commit with a message that explains *why*, and an AI co-author trailer.

## The commit history

The history is real. Every commit was made when the work was done, in the order it was done, and the dates are the true dates. It reads like a development log on purpose: commits note what broke along the way, such as the stale read after restart, the Windows truncation error and the flaky leader lookup, and how each was fixed. Every commit builds and passes its own tests.

## What this demonstrates, and what it doesn't

It demonstrates that, with clear standards and mechanical enforcement, an AI can build a non-trivial distributed system that is tested against faults, documented, and reviewable by a human who is still learning the language.

It doesn't demonstrate production readiness. keyvee has no end-to-end benchmarks, no security (no TLS, no auth), no membership changes, and has only been tested in the ways listed on the [Testing](testing.md) page. It is a well-tested learning project, and the docs try never to claim more than that.
