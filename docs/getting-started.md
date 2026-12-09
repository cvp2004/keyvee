---
title: Getting started
nav_order: 2
permalink: /getting-started/
---

# Getting started
{: .no_toc }

This page is the quick tour, with a look under the hood. For step-by-step instructions with every command and its expected output, see [Using keyvee](user-guide/index.md): [single node](user-guide/single-node.md) or [three-node cluster](user-guide/cluster.md).

1. TOC
{:toc}

---

## Requirements

- Go 1.27 or newer. Nothing else: keyvee uses only the standard library.
- To run the local-cluster script: Bash (`scripts/cluster.sh`) on Linux or macOS, PowerShell (`scripts\cluster.ps1`) on Windows. Both take the same commands.

## Build

```
git clone https://github.com/cvp2004/keyvee.git
cd keyvee
go build -o bin/ ./cmd/...
```

You get two programs:

| Binary | What it is |
|---|---|
| `bin/keyveed` | The server. Run one per node. |
| `bin/keyvee` | The command-line client. |

## One node

```
bin/keyveed                          # serves on localhost:7001, data in ./data/n1
bin/keyvee put name alice    # in another terminal
bin/keyvee get name
alice
```

A single node is already durable (stop it, start it, your data is there) but not fault-tolerant: if it's down, the store is down.

## A three-node cluster

Every node gets the same `-peers` list and its own `-id`:

```
P=n1=localhost:7001,n2=localhost:7002,n3=localhost:7003
bin/keyveed -id n1 -peers $P &
bin/keyveed -id n2 -peers $P &
bin/keyveed -id n3 -peers $P &
```

Or use the script, which does the same and keeps logs in `data/<id>.log`:

```
scripts/cluster.sh start            # Linux, macOS, Git Bash
.\scripts\cluster.ps1 start          # Windows PowerShell
```

The examples below use the bash script. On Windows, use `.\scripts\cluster.ps1` with the same arguments (`kill n2`, `restart n2`, `wipe`). If PowerShell refuses to run scripts, run `powershell -ExecutionPolicy Bypass -File scripts\cluster.ps1 start` instead.

Give the client every node. It finds the leader on its own:

```
E=localhost:7001,localhost:7002,localhost:7003
bin/keyvee -endpoints $E put color blue
bin/keyvee -endpoints $E status
ENDPOINT        ID  ROLE      TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  follower  1     localhost:7002  2       2
localhost:7002  n2  leader    1     localhost:7002  2       2
localhost:7003  n3  follower  1     localhost:7002  2       2
```

## Watch a failover

Kill the leader and keep using the cluster:

```
scripts/cluster.sh kill n2            # the leader in the output above
bin/keyvee -endpoints $E get color
blue
bin/keyvee -endpoints $E status
ENDPOINT        ID  ROLE         TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  follower     4     localhost:7003  4       4
localhost:7002  -   unreachable  -     -               -       -
localhost:7003  n3  leader       4     localhost:7003  4       4
```

The term jumped from 1 to 4: the first elections after the crash split their votes, and nodes retried with fresh random timeouts until one won. Bring the node back and it catches up from its own disk plus whatever the leader sends it:

```
scripts/cluster.sh restart n2
scripts/cluster.sh wipe               # stop everything and delete ./data
```

## CLI reference

```
keyvee [-endpoints host:port,...] [-timeout 5s] <command> [args]

put <key> <value>     store value under key
get <key>             print the value under key
delete <key>          delete key
status                show every node's role, term and progress
shell                 start an interactive session (help, exit inside it)
help                  list commands and flags
```

Every node answers every command, so `-endpoints` with one address pins you to that node: a follower forwards writes to the leader and serves reads from its own up-to-date copy. For a session on one node:

```
bin/keyvee -endpoints localhost:7002 shell
```

Exit codes: `0` success, `1` the command failed (e.g. key not found), `2` bad command line.

## Server flags

| Flag | Default | Meaning |
|---|---|---|
| `-id` | `n1` | This node's ID; must appear in `-peers` |
| `-peers` | `n1=localhost:7001` | Every node as `id=host:port`, comma-separated |
| `-data-dir` | `data/<id>` | Where the write-ahead log and snapshot live |

A node serves clients and its peers on the same port.

## Using the Go client

```go
c, err := client.New([]string{"localhost:7001", "localhost:7002", "localhost:7003"})
if err != nil { ... }

ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()

err = c.Put(ctx, "x", []byte("5"))
val, err := c.Get(ctx, "x")
if errors.Is(err, client.ErrNotFound) { ... }
err = c.Delete(ctx, "x")
```

The client handles the cluster for you. It follows leader hints, skips dead nodes, backs off while an election runs, and tags writes so a retry can't apply twice. The full wire format is in the [API reference](api.md).

## Running the tests

```
go test ./...                        # everything, a few seconds
go test -race ./...                  # with the race detector (needs cgo)
golangci-lint run ./...              # lint, see .golangci.yml
KEYVEE_SEED=17 go test ./internal/raft -run TestRandomFaults -v   # replay one simulation
```
