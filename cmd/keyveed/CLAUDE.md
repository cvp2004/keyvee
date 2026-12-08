# cmd/keyveed/

**Responsibility:** the `keyveed` server binary. Parses flags into a config, runs `internal/server`, stops on a signal.
**Status:** ✅ `-id`, `-peers`, `-data-dir` (default `data/<id>`); logs to stderr.
**May import:** `internal/server` + standard library.

## Rules

- **Thin `main`:** `main` → `run` → build config → `server.New(cfg)` → `Run(ctx)`. No other logic here.
- Stop on Ctrl+C / SIGTERM through a `context` from `signal.NotifyContext`, passed to the server for graceful shutdown.
- Flags map one-to-one onto fields of the server's config struct. Defaults live in that config, not in flag definitions spread across the code.
- `run` returns an `error`. `main` prints it as `keyveed: <error>` and exits 1.
