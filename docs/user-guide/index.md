---
title: Using keyvee
nav_order: 3
has_children: true
permalink: /user-guide/
---

# Using keyvee
{: .no_toc }

Everything you need to run keyvee and work with your data: the commands, how to use them, and what each one prints. For how it works inside, see [How it works](../how-it-works/index.md).

1. TOC
{:toc}

---

## Pick a setup

| Setup | Use it for | Survives a node failure | Guide |
|---|---|---|---|
| **Single node** | Trying the commands, local development | No: if the node stops, the data is unavailable until it restarts (nothing is lost) | [Single node](single-node.md) |
| **Three-node cluster** | Seeing replication and failover | Yes: keeps working while any 2 of the 3 nodes run | [Cluster](cluster.md) |

Both guides start from the two programs below.

## Get the programs

You need Go 1.27 or newer.

```
git clone https://github.com/cvp2004/keyvee.git
cd keyvee
go build -o bin/ ./cmd/...
```

| Program | What it is |
|---|---|
| `bin/keyveed` | The server. One process per node. |
| `bin/keyvee` | The command-line client. |

On Windows the files are `bin\keyveed.exe` and `bin\keyvee.exe`; you can type them as `bin\keyveed` and `bin\keyvee`.

## Server flags (`keyveed`)

| Flag | Default | Meaning |
|---|---|---|
| `-id` | `n1` | This node's name. Must appear in `-peers`. |
| `-peers` | `n1=localhost:7001` | Every node in the cluster as `id=host:port`, comma-separated. The same list on every node. This node serves clients and other nodes on its own address. |
| `-data-dir` | `data/<id>` | Where the node keeps its log and snapshot. Keep it to keep your data. |

## Client flags (`keyvee`)

Flags go **before** the command: `keyvee -endpoints localhost:7002 get name`.

| Flag | Default | Meaning |
|---|---|---|
| `-endpoints` | `localhost:7001` | Server addresses, comma-separated. Any node answers, so one address is enough. With several, the client moves on if one is down. |
| `-timeout` | `5s` | How long a command may take, retries included. In the shell, the limit is per command. |

## Commands

| Command | Does | Prints on success |
|---|---|---|
| `put <key> <value>` | Stores `value` under `key`, replacing any old value | Nothing |
| `get <key>` | Reads the value under `key` | The value, then a newline |
| `delete <key>` | Removes `key`. Deleting a missing key is not an error. | Nothing |
| `status` | Asks every endpoint for its role, term and progress | A table (see below) |
| `shell` | Opens an interactive session | A prompt |
| `help` | Lists commands and flags | The help text |

**Keys and values:**

- A key is 1 to 1024 bytes of text. A value is up to 1 MiB and may be empty.
- On the command line, quote anything with spaces: `keyvee put "my key" "hello world"`.
- In the shell, the key is one word and the value is the rest of the line: `put note hello world`.
- Writes are confirmed: once `put` or `delete` returns with exit code 0, every later `get`, on any node, sees the change.

### `status` output

```
ENDPOINT        ID  ROLE      TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  leader    1     localhost:7001  2       2
localhost:7002  n2  follower  1     localhost:7001  2       2
localhost:7003  -   unreachable  -  -               -       -
```

| Column | Meaning |
|---|---|
| `ENDPOINT` | The address asked |
| `ID` | The node's `-id`; `-` if it didn't answer |
| `ROLE` | `leader` (orders all writes), `follower`, `candidate` (an election is running), or `unreachable` |
| `TERM` | The election round. It goes up by one or more on every election. |
| `LEADER` | Who this node thinks leads; `?` if it doesn't know |
| `COMMIT` | How many log entries are confirmed by a majority |
| `APPLIED` | How many of them this node has applied to its data. Catches up to `COMMIT`. |

`status` always exits 0, even when some nodes are unreachable: the table is the answer.

### The shell

`keyvee shell` keeps one connection open and runs commands until you type `exit` (or press Ctrl+D / Ctrl+Z then Enter, or Ctrl+C). It starts by showing the node's status:

```
$ bin/keyvee shell
keyvee session on localhost:7001. Type help for commands, exit to leave.
ENDPOINT        ID  ROLE    TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  leader  1     localhost:7001  6       6
keyvee@localhost:7001> put note hello world
keyvee@localhost:7001> get note
hello world
keyvee@localhost:7001> get nothing
keyvee: key "nothing" not found
keyvee@localhost:7001> put x
usage: put <key> <value>
keyvee@localhost:7001> exit
```

Inside it, `help` lists the commands, and a failed command doesn't end the session.

## Exit codes and errors

| Exit code | Meaning |
|---|---|
| `0` | Success |
| `1` | The command ran and failed |
| `2` | Bad command line: unknown command, wrong number of arguments, bad flag |

Errors go to stderr, prefixed with `keyvee:`.

| You see | Meaning | What to do |
|---|---|---|
| `keyvee: key "x" not found` | `get` of a key that doesn't exist | Nothing: it's an answer |
| `usage: keyvee put <key> <value>` | Wrong number of arguments | Fix the command |
| `keyvee: unknown command "x" (run "keyvee help")` | Misspelled command | See `keyvee help` |
| `keyvee: key must not be empty`, `keyvee: key is 1025 bytes; max is 1024` | Invalid key | Use a shorter, non-empty key |
| `keyvee: no leader elected yet` | The nodes can't agree on a leader: fewer than a majority are running, or an election is under way | Start more nodes, or retry in a second |
| `keyvee: context deadline exceeded (last error: ... connection refused ...)` | No node answered within `-timeout` | Check the server is running and `-endpoints` is right |
