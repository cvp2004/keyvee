# keyvee

A distributed, linearizable key-value store built on a from-scratch implementation of the
[Raft consensus algorithm](https://raft.github.io/raft.pdf), written in Go as a learning project.
Built by an AI assistant (Claude) under its owner's supervision; see [How this was built](https://cvp2004.github.io/keyvee/process/).

## Evolution

| Stage | Milestone | Status |
|-------|-----------|--------|
| 🥚 Egg | Single-node KV server (`Get` / `Put` / `Delete`) over the network | ✅ |
| 1 | Raft leader election | ✅ |
| 2 | Log replication & commit | ✅ |
| 3 | Persistence: WAL, snapshots, crash recovery | ✅ |
| 4 | Linearizable clients: dedup, leader redirect, read-index reads | ✅ |
| 5 | Fault-injection harness: drops, delays, reordering, partitions, crashes | ✅ |
| ✨ | Stretch: membership changes, sharding across multiple Raft groups, metrics | ⬜ |

⬜ not started · 🚧 in progress · ✅ done.

## Layout

```
api/                wire contract shared by server and clients
client/             public Go client (the CLI uses this, never internal/)
cmd/keyveed/        server daemon
cmd/keyvee/         CLI client
internal/server/    assembles a node from config; lifecycle and shutdown
internal/kv/        state machine (the key-value map)
internal/raft/      consensus: elections, replication, snapshots
internal/storage/   write-ahead log and snapshot persistence
internal/transport/ RPC between nodes and clients
docs/               design documents and the GitHub Pages site
scripts/            development checks; cluster.sh (bash) and cluster.ps1 (PowerShell) run a local 3-node cluster
```

Every package directory has a `CLAUDE.md` with its responsibility, allowed imports and rules.

## Docs

**Documentation site: <https://cvp2004.github.io/keyvee/>.** It explains how keyvee works end to end, what happens in each failure scenario, the engineering problems solved along the way, and the design decisions with the options considered. Its source is the Markdown in [`docs/`](docs/).

The reference documents below are also served on the site:

- [Architecture](docs/ARCHITECTURE.md): components, dependency rules, request flow, invariants
- [Code standards](docs/CODE_STANDARDS.md): naming, comments, clean code, SOLID, errors, concurrency, tests, review checklist
- [API: data model and wire format](docs/api.md): keys, values, RPC-style JSON-over-HTTP endpoints, error codes, Go client API
- `CLAUDE.md` (root and per package): working rules for AI assistants and contributors

## Run it

Step-by-step guides, with every command and its expected output: [single node](https://cvp2004.github.io/keyvee/user-guide/single-node/) and [three-node cluster](https://cvp2004.github.io/keyvee/user-guide/cluster/).

A three-node cluster on one machine (each in its own terminal, or with `&`):

```
go build -o bin/ ./cmd/...
P=n1=localhost:7001,n2=localhost:7002,n3=localhost:7003
bin/keyveed -id n1 -peers $P
bin/keyveed -id n2 -peers $P
bin/keyveed -id n3 -peers $P

bin/keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 put name alice
bin/keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 get name   # alice
```

A single node needs no flags: `bin/keyveed` serves on `localhost:7001`.

Or let the script do it, then crash the leader and watch the cluster recover:

```
scripts/cluster.sh start
bin/keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 status
scripts/cluster.sh kill n2         # whichever node `status` shows as leader
bin/keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 status
scripts/cluster.sh restart n2
scripts/cluster.sh wipe            # stop all and delete ./data
```

On Windows, run the same commands from PowerShell with `scripts\cluster.ps1` (for example `.\scripts\cluster.ps1 start`, then `bin\keyvee ...`). If PowerShell refuses to run scripts, use `powershell -ExecutionPolicy Bypass -File scripts\cluster.ps1 start`.

## CLI

```
keyvee [-endpoints host:port,...] [-timeout 5s] <command> [args]

keyvee put <key> <value>   # store value under key
keyvee get <key>           # print the value under key
keyvee delete <key>        # remove key
keyvee status              # every node's role, term, commit and applied index
keyvee shell               # interactive session: a prompt that runs the commands above
keyvee help                # list commands and flags
```

Any node answers: a follower forwards writes to the leader and serves reads from its own copy, after checking with the leader that the copy is current. So `-endpoints localhost:7002` really talks to n2. A session pinned to one node:

```
$ keyvee -endpoints localhost:7002 shell
keyvee session on localhost:7002. Type help for commands, exit to leave.
ENDPOINT        ID  ROLE      TERM  LEADER          COMMIT  APPLIED
localhost:7002  n2  follower  1     localhost:7001  1       1
keyvee@localhost:7002> put name alice smith
keyvee@localhost:7002> get name
alice smith
keyvee@localhost:7002> exit
```

In a session, a value may contain spaces, `-timeout` applies to each command, and one client (one session ID) serves every command.

```
$ keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 status
ENDPOINT        ID  ROLE      TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  leader    1     localhost:7001  2       2
localhost:7002  n2  follower  1     localhost:7001  2       2
localhost:7003  -   unreachable  -  -               -       -
```

There are no CLI commands to kill a node or run a fault scenario. Killing a process is the OS's job (Ctrl+C a `keyveed`), and the fault scenarios live in the test suites, where their results are checked automatically. See [Testing](https://cvp2004.github.io/keyvee/testing/).

## Development

```
golangci-lint run ./...      # lint + format (config: .golangci.yml)
bash scripts/check-todos.sh  # TODO format
go build ./...
go test -race ./...
```

Install the linter (version pinned to match CI):

```
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
```

Installed tools land in `$(go env GOPATH)/bin`; add it to `PATH`. `go test -race` needs cgo and a 64-bit C compiler; CI always runs it.

## Contributing

Read [`docs/CODE_STANDARDS.md`](docs/CODE_STANDARDS.md) and the `CLAUDE.md` of the package you are changing. A change is done when the commands under Development pass and the docs it affects are updated in the same change. Commits follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat(cli): ...`, `docs: ...`) and each one builds and passes tests on its own.

## License

[MIT](LICENSE)
