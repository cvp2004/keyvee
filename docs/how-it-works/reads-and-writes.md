---
title: Reads and writes
parent: How it works
nav_order: 4
permalink: /how-it-works/reads-and-writes/
---

# Linearizable reads and exactly-once writes
{: .no_toc }

Raft gives you an agreed log. Turning that into a store that clients can't catch out takes two more mechanisms, one for each direction.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

---

## Reads: why "ask the leader" isn't enough

The obvious read path is to send `Get` to the leader and return what's in its map. It's wrong in two ways, and keyvee hit both:

1. **A deposed leader doesn't know it's deposed.** If it's cut off from the others, a new leader may already have accepted newer writes. The old one keeps happily serving stale values.
2. **A new leader may not have applied everything yet.** After a full-cluster restart, every node's map starts empty and is rebuilt as entries are re-applied. A test caught a freshly elected leader answering "not found" for a key that had been committed before the restart.

## ReadIndex

The fix is **ReadIndex** (§6.4 of Diego Ongaro's dissertation). Before answering a read, the leader:

1. **Waits until it has committed an entry from its own term** (its no-op). From then on its `commitIndex` covers every write any earlier leader acknowledged.
2. **Records `readIndex = commitIndex`** and starts a new numbered heartbeat round.
3. **Waits for a majority to echo that round.** Each echo proves that a follower still accepted it as leader *after the read arrived*, so no newer leader can have committed anything yet.
4. **Waits until its map has applied `readIndex`**, then reads.

That costs one round of heartbeats, but nothing goes into the log and nothing touches the disk. The alternatives were to put every read through the log (a disk write per read) or to use time-based **leases** (fast, but only correct if clocks behave). The [decision log](../decisions.md) compares them.

### Reads on followers

A follower runs the same check through the leader. It asks the leader for a read index (`POST /raft/v1/ReadIndex`); the leader does steps 1–3 and replies with the index. The follower then waits until **its own** copy has applied that index, and answers from it. That is just as linearizable as a read on the leader (dissertation §6.4), costs one extra round trip, and spreads the work of serving data across the cluster.

### Writes on followers

A follower forwards `Put` and `Delete` to the leader (`POST /raft/v1/Put`, `/Delete`) and passes back its answer. The leader never forwards again, so a request takes at most one extra hop. If the leader stepped down in the meantime, the client gets `UNAVAILABLE` and retries through the same node.

Together, these mean **any node answers any request**, so a client given one node's address (`keyvee -endpoints localhost:7002 get x`) works through that node without ever being redirected.

## Writes: the lost reply problem

Networks lose replies, not just requests. Consider:

```
client: Put x=1    →  committed and applied, but the reply is lost
client: (timeout, retries) Put x=1 → ...
meanwhile another client: Put x=2 → committed
the retry of Put x=1 arrives → committed → x is 1 again
```

The client wrote `x=1` once, but it took effect twice, and the second copy silently undid someone else's write. No single node misbehaved, yet the result isn't linearizable.

## Client sessions

The fix (dissertation §6.3) is to make writes identifiable:

| Field | Set by the client |
|---|---|
| `client_id` | Random, chosen once per client |
| `seq` | 1, 2, 3, ... per write. **A retry reuses its `seq`.** |
| `first_pending` | The oldest `seq` this client is still waiting on |

These fields travel in the log entry. When the state machine applies a write, it checks `(client_id, seq)` against the seqs it has already applied for that client. A duplicate is acknowledged but not applied again. Because the check runs inside the replicated state machine, every node makes the same decision, and the session table is included in snapshots so a restored node still remembers.

### Why a set, not "highest seq seen"

A simpler design remembers only the highest `seq` per client and treats anything lower as a duplicate. That breaks as soon as one client has two writes in flight: if `seq 6` commits before `seq 5`, the second would be thrown away as a "duplicate" even though it never ran. keyvee's client is safe for concurrent use, so it keeps the **set** of applied seqs. `first_pending` tells the server which old entries it can forget, which keeps the set small.

### What's not handled

Sessions never expire, so the server keeps one small record per client ID it has ever seen. Expiring them safely needs a notion of time that's part of the log (every node must expire the same session at the same point). It's a known limitation, listed in [Design decisions](../decisions.md).

## What the client does for you

| The server says | The client |
|---|---|
| Success, `NOT_FOUND`, `INVALID_ARGUMENT` | Returns it. These are definite answers. |
| `NOT_LEADER` with an address | Remembers that leader and retries there immediately (current servers forward instead, but the client still handles it) |
| `UNAVAILABLE`, no answer, or a 1s attempt timeout | Backs off (20ms, doubling up to 1s) and tries the next node |
| Your `ctx` expires | Returns `ErrTimeout`. The write may or may not have happened. |

Retries *inside* one `Put` call reuse its `seq`, so they can never apply twice. Calling `Put` again after `ErrTimeout` is a **new** write with a new `seq`. For a plain `Put` of the same value, that is harmless. Code that needs to know whether the first one landed should read the key afterwards.
