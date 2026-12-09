---
title: Cluster
parent: Using keyvee
nav_order: 2
permalink: /user-guide/cluster/
---

# Three-node cluster
{: .no_toc }

Three servers on `localhost:7001`, `7002` and `7003`, on one machine. The cluster keeps working while any **2 of the 3** run. Build the programs first ([Get the programs](index.md#get-the-programs)). Commands are shown with `/`; on Windows type `\`. The outputs below are from a real run: your `TERM`, `COMMIT` and `APPLIED` numbers, and which node leads, will differ.

1. TOC
{:toc}

---

## 1. Start the cluster

**With the script** (starts all three in the background, logs in `data/<id>.log`):

| Bash (Linux, macOS, Git Bash) | PowerShell (Windows) |
|---|---|
| `scripts/cluster.sh start` | `.\scripts\cluster.ps1 start` |

If PowerShell refuses to run scripts: `powershell -ExecutionPolicy Bypass -File scripts\cluster.ps1 start`.

The script checks before it starts anything, and stops with a message instead of starting a broken cluster:

| You see | Meaning | What to do |
|---|---|---|
| `n1 is already running (pid 11748); stop it first: ...` | This cluster is already up | Use it, or `stop` it first |
| `port 7001, needed by n1, is in use by <program> (pid 1234)` | Another program (or a node you started by hand) holds the port | Stop that program. The bash script can't name it; it shows how to find it. |
| `n3 exited at startup; last lines of data/n3.log:` followed by the error | The node started and failed, e.g. its data folder is damaged | Read the error; `wipe` to start over |

Use one script per cluster: the bash and PowerShell scripts don't read each other's process IDs. The PowerShell script's `kill` and `stop` also find nodes you started by hand, through their ports; the bash script can't, and tells you to stop those with Ctrl+C.

**Or by hand**, one terminal per node. Every node gets the same `-peers` list:

```
bin/keyveed -id n1 -peers n1=localhost:7001,n2=localhost:7002,n3=localhost:7003
bin/keyveed -id n2 -peers n1=localhost:7001,n2=localhost:7002,n3=localhost:7003
bin/keyveed -id n3 -peers n1=localhost:7001,n2=localhost:7002,n3=localhost:7003
```

Each keeps its data in `data/<id>`. A node started alone shows `candidate` and keeps holding elections: it needs a second node to win one.

## 2. Check it

Give the client all three addresses. Saving them in a variable saves typing:

```
E=localhost:7001,localhost:7002,localhost:7003      # bash
$E="localhost:7001,localhost:7002,localhost:7003"   # PowerShell
```

```
$ bin/keyvee -endpoints $E status
ENDPOINT        ID  ROLE      TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  leader    1     localhost:7001  1       1
localhost:7002  n2  follower  1     localhost:7001  1       1
localhost:7003  n3  follower  1     localhost:7001  1       1
```

One `leader`, two `follower`s, all naming the same leader. Which node leads, and the term, can differ from run to run.

## 3. Store and read, through any node

Every node answers every command, so you can write through one and read through another:

```
$ bin/keyvee -endpoints localhost:7002 put city paris
$ bin/keyvee -endpoints localhost:7003 get city
paris
$ bin/keyvee -endpoints localhost:7003 delete city
$ bin/keyvee -endpoints localhost:7001 get city
keyvee: key "city" not found
```

A read never returns an old value: once `put` succeeds, every node returns the new value.

**A session on one node:**

```
$ bin/keyvee -endpoints localhost:7002 shell
keyvee session on localhost:7002. Type help for commands, exit to leave.
ENDPOINT        ID  ROLE      TERM  LEADER          COMMIT  APPLIED
localhost:7002  n2  follower  1     localhost:7001  4       4
keyvee@localhost:7002> put pet cat
keyvee@localhost:7002> get pet
cat
keyvee@localhost:7002> exit
```

## 4. Lose the leader

Stop the node that `status` shows as leader (here n1):

| Script, bash | Script, PowerShell | By hand |
|---|---|---|
| `scripts/cluster.sh kill n1` | `.\scripts\cluster.ps1 kill n1` | Ctrl+C in n1's terminal |

Within about a second, the other two elect a new leader. Commands keep working: with all three endpoints, the client skips the stopped one.

```
$ bin/keyvee -endpoints $E get pet
cat
$ bin/keyvee -endpoints $E status
ENDPOINT        ID  ROLE         TERM  LEADER          COMMIT  APPLIED
localhost:7001  -   unreachable  -     -               -       -
localhost:7002  n2  follower     2     localhost:7003  3       3
localhost:7003  n3  leader       2     localhost:7003  3       3
$ bin/keyvee -endpoints $E put shape circle
```

The term went up: a new election was held.

## 5. Lose the majority

Stop a second node (here n2). One node out of three is not a majority, so the cluster **stops answering** rather than risk giving wrong answers. Reads and writes fail after `-timeout`:

```
$ bin/keyvee -endpoints $E status
ENDPOINT        ID  ROLE         TERM  LEADER  COMMIT  APPLIED
localhost:7001  -   unreachable  -     -       -       -
localhost:7002  -   unreachable  -     -       -       -
localhost:7003  n3  follower     2     ?       4       4
$ bin/keyvee -endpoints $E get pet
keyvee: context deadline exceeded (last error: ...)
```

No confirmed data is lost; it's only unavailable.

## 6. Bring nodes back

| Script, bash | Script, PowerShell | By hand |
|---|---|---|
| `scripts/cluster.sh restart n2` | `.\scripts\cluster.ps1 restart n2` | Rerun n2's `keyveed` command |

As soon as two nodes run, there's a leader again and everything works, including writes made before the failure:

```
$ bin/keyvee -endpoints $E get shape
circle
```

Restart n1 too. A returning node catches up on what it missed; within a moment its `COMMIT` and `APPLIED` match the others:

```
$ bin/keyvee -endpoints $E status
ENDPOINT        ID  ROLE      TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  follower  10    localhost:7003  5       5
localhost:7002  n2  follower  10    localhost:7003  5       5
localhost:7003  n3  leader    10    localhost:7003  5       5
```

## 7. Stop or start over

| | Bash | PowerShell | By hand |
|---|---|---|---|
| Stop all, keep data | `scripts/cluster.sh stop` | `.\scripts\cluster.ps1 stop` | Ctrl+C each node |
| Stop all, delete data | `scripts/cluster.sh wipe` | `.\scripts\cluster.ps1 wipe` | Ctrl+C each node, then delete `data/` |

After `stop`, `start` brings the cluster back with all its data.

## Rules for a healthy cluster

- **Same `-peers` on every node.** Nodes don't discover each other; the list is the cluster.
- **Keep each `-data-dir`.** A node that loses its data and rejoins under the same ID can break the cluster's guarantees. To reset, wipe **all** nodes.
- **Keep a majority running.** 2 of 3 is enough; 1 of 3 answers nothing.
- To see what a node is doing, read its log: the terminal, or `data/<id>.log` with the scripts.
