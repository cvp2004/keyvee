---
title: Single node
parent: Using keyvee
nav_order: 1
permalink: /user-guide/single-node/
---

# Single node
{: .no_toc }

One server on `localhost:7001`. The defaults of both programs point here, so no flags are needed. Build the programs first ([Get the programs](index.md#get-the-programs)). Commands are shown with `/`; on Windows type `\` (`bin\keyvee`).

1. TOC
{:toc}

---

## 1. Start the server

```
bin/keyveed
```

It keeps running in this terminal and logs to it:

```
time=... level=INFO msg="became candidate" node=n1 term=1
time=... level=INFO msg="became leader" node=n1 term=1
```

`became leader` means it's ready. Data goes in `data/n1`. Open a **second terminal** in the same folder for the client.

## 2. Check it

```
$ bin/keyvee status
ENDPOINT        ID  ROLE    TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  leader  1     localhost:7001  1       1
```

## 3. Store, read and delete

```
$ bin/keyvee put name alice
$ bin/keyvee get name
alice
$ bin/keyvee put name bob          # replaces the old value
$ bin/keyvee get name
bob
$ bin/keyvee delete name
$ bin/keyvee get name
keyvee: key "name" not found
$ bin/keyvee put greeting "hello world"
$ bin/keyvee get greeting
hello world
```

`put` and `delete` print nothing when they succeed. Check exit codes with `echo $?` (bash) or `$LASTEXITCODE` (PowerShell): `0` success, `1` failed (e.g. not found), `2` bad command line.

## 4. Or use the shell

```
$ bin/keyvee shell
keyvee session on localhost:7001. Type help for commands, exit to leave.
ENDPOINT        ID  ROLE    TERM  LEADER          COMMIT  APPLIED
localhost:7001  n1  leader  1     localhost:7001  6       6
keyvee@localhost:7001> put city paris
keyvee@localhost:7001> get city
paris
keyvee@localhost:7001> exit
```

## 5. Stop and restart

Stop the server with **Ctrl+C** in its terminal. Start it again with the same command:

```
bin/keyveed
```

```
$ bin/keyvee get city
paris
```

Everything confirmed before the stop is still there. While the server is down, commands wait for `-timeout` (5 seconds), then fail with exit code 1:

```
$ bin/keyvee get city
keyvee: context deadline exceeded (last error: Post "http://localhost:7001/v1/Get": dial tcp ...: connection refused)
```

## 6. Start over

Stop the server, delete its data folder, start it again:

```
rm -rf data/n1                          # bash
Remove-Item -Recurse -Force data\n1     # PowerShell
```

## Other port or folder

```
bin/keyveed -peers n1=localhost:8000 -data-dir /tmp/kv
bin/keyvee -endpoints localhost:8000 get name
```

Next: run three nodes in the [Cluster](cluster.md) guide.
