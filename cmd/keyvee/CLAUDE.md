# cmd/keyvee/

**Responsibility:** the `keyvee` CLI. Parses arguments, calls `client`, prints results.
**Status:** ✅ `put`, `get`, `delete`, `status`, `shell` (interactive session: `shell.go`), `help`.
**May import:** `client` + standard library. **Never `api` or `internal/`.**

## Rules

- **The CLI holds no business logic.** Anything a Go program would also need belongs in `client`.
- Commands are entries in the `commands` table. Add a command by adding an entry, not a branch in `run`. Usage text is generated from the table.
- Command names say what they do, using the API's words (`put`, `get`, `delete`, `status`, `shell`). No themed or clever names.
- **Output:** results go to stdout and errors to stderr as `keyvee: <error>`. Successful writes print nothing.
- **Exit codes:** `exitOK` 0, `exitError` 1 (the command failed), `exitUsage` 2 (bad command line).
- `run` gets stdin, stdout, stderr and the `dial` function through an `env` struct and returns an exit code. `main` is the only caller of `os.Exit`.
- Commands get a `term` (client, terminal, `-timeout`, the command list). An `interactive` command (the shell) isn't bound by `-timeout`; each command it runs is. The shell reads input on its own goroutine so Ctrl+C works at the prompt.

## Testing

`main_test.go` drives `run` with `fakeKV` (in-memory). Any new command needs a test there. The fake must behave like the real client, e.g. return `client.ErrNotFound` for a missing key.
