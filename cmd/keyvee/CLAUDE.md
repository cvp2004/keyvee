# cmd/keyvee/

**Responsibility:** the `keyvee` CLI. Parses arguments, calls `client`, prints results.
**Status:** ✅ `catch`, `dex`, `release`, `help`. Real calls fail until `client` is implemented.
**May import:** `client` + standard library. **Never `api` or `internal/`.**

## Rules

- **The CLI holds no business logic.** Anything a Go program would also need belongs in `client`.
- Commands are entries in the `commands` table. Add a command by adding an entry, not a branch in `run`. Usage text is generated from the table.
- Command names follow the Pokémon theme (`catch`, `dex`, `release`; planned `faint`, `battle`). Each `about` text names the plain operation in parentheses, e.g. `(put)`.
- **Output:** results go to stdout and errors to stderr as `keyvee: <error>`. Successful writes print nothing.
- **Exit codes:** `exitOK` 0, `exitError` 1 (the command failed), `exitUsage` 2 (bad command line).
- `run` gets stdout, stderr and the `dial` function through an `env` struct and returns an exit code. `main` is the only caller of `os.Exit`.

## Testing

`main_test.go` drives `run` with `fakeKV` (in-memory). Any new command needs a test there. The fake must behave like the real client, e.g. return `client.ErrNotFound` for a missing key.
