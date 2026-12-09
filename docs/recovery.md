---
title: Recovery scenarios
nav_order: 4
permalink: /recovery/
---

# Recovery scenarios
{: .no_toc }

What happens when things go wrong, what a client notices, and which test proves it. Timings assume the defaults: 50ms ticks, election timeout 0.5–1s.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

---

## At a glance

| Failure | Cluster keeps working? | Client sees | Data lost? |
|---|---|---|---|
| Leader crashes | Yes, after an election (~0.5–1.5s) | A pause, then success | No |
| One follower crashes | Yes, no pause | Nothing | No |
| Follower returns after a long outage | Yes | Nothing | No |
| Every node crashes and restarts | Yes, once a majority is back | `UNAVAILABLE` until then | No |
| Leader partitioned into the minority | Yes, on the majority side | Pause of up to one election timeout | Unacknowledged writes on the minority side are discarded |
| No majority anywhere | **No**: refuses writes and reads | `UNAVAILABLE` / `ErrTimeout` | No |
| Lossy, slow, duplicating, reordering network | Yes, more slowly | Higher latency | No |
| Crash in the middle of a disk write | Yes | Nothing | Only the unacknowledged write |
| Disk corruption in the middle of the WAL | That node refuses to start | Nothing, if a majority is healthy | Not from the cluster |
| Disk write fails (e.g. full) | That node stops | Nothing, if a majority is healthy | No |
| A reply is lost and the client retries | Yes | Success, applied once | No |

The rule behind every "yes": **as long as a majority of nodes is up and can talk to each other, the cluster works.** Three nodes survive one failure; five survive two.

---

## Leader crashes

1. Followers stop receiving heartbeats.
2. The first to time out becomes a candidate in a new term and asks for votes. Only a node holding every committed entry can win (the election restriction).
3. The new leader appends a no-op and commits it, which settles any writes the old leader left half-finished.
4. Clients that were talking to the old leader get connection errors or timeouts, move on to another node, and retry there; a follower forwards the request to the new leader once it knows who that is. Writes carry the same `seq`, so nothing is applied twice.

A write that the old leader **acknowledged** is committed, so it survives. A write it hadn't acknowledged yet may or may not survive; the client didn't get success, so either outcome is valid.

**Tests:** `TestClusterSurvivesLeaderCrash`, `TestNewLeaderTakesOverWhenLeaderIsCutOff`, and the [chaos test](testing.md#end-to-end-linearizability-under-crashes), which kills the leader repeatedly under load.

## A follower crashes and comes back

Nothing visible happens: the leader still has a majority. When the follower restarts it reloads its snapshot and WAL, rejoins as a follower, and the leader fills the gap with `AppendEntries`. If the gap was compacted away on the leader, it gets an `InstallSnapshot` instead.

**Tests:** `TestRestartedFollowerCatchesUp`, `TestFollowerFarBehindCatchesUpBySnapshot` (real servers over HTTP), `TestFollowerBehindCompactedLogCatchesUpBySnapshot` (simulator).

## The whole cluster restarts

Each node reloads its own disk. Until a majority is back, there's no leader and clients get `UNAVAILABLE`. Once a leader is elected, it commits a no-op, learns its commit index, and every node re-applies its log.

This is where the trickiest bug in the project lived. The new leader's in-memory map was still empty while it re-applied, and an early `Get` reported a committed key as missing. ReadIndex's "wait until applied" step fixed it; see [Engineering challenges](engineering.md#a-stale-read-after-restart).

**Tests:** `TestWholeClusterRestartKeepsData`, `TestClusterRecoversAfterEveryNodeRestarts`, `TestSingleNodeKeepsDataAcrossRestart`.

## The leader ends up in the minority of a partition

```mermaid
flowchart LR
    subgraph minority
        A[n1 old leader]
    end
    subgraph majority
        B[n2] --- C[n3]
    end
    A -. cut .- B
```

- **Majority side:** n2 and n3 stop hearing from n1, elect a new leader in a higher term, and carry on.
- **Minority side:** n1 still thinks it leads. It can accept writes but never commit them; it can't confirm a ReadIndex round, so it serves no reads. Within one election timeout, check-quorum notices it has heard from nobody, and n1 steps down and answers `UNAVAILABLE`.
- **When the partition heals:** n1 sees the higher term, becomes a follower, and its uncommitted entries are overwritten by the new leader's log. Nobody was told those writes succeeded, so nothing acknowledged is lost.

**Tests:** `TestMajorityReelectsWhenLeaderIsPartitioned`, `TestIsolatedLeaderStepsDown`, `TestDeposedLeaderCannotConfirmRead`, `TestUncommittedEntriesOfDeposedLeaderAreReplaced`.

## One-way failures

A link can fail in just one direction: the leader's heartbeats still arrive, but replies never come back. Followers never time out because they keep hearing heartbeats, yet the leader can't commit anything. Without check-quorum that would be stuck for good. With it, the leader steps down, the followers stop hearing heartbeats, and they elect someone who can actually reach them.

**Test:** `TestLeaderThatCanSendButNotReceive` (10 seeds).

## No majority anywhere

If the cluster splits so that no side has a majority, nothing can commit and no read can be confirmed, so **every request fails**. That's deliberate: a side without a majority can't know what the other side has committed, so it can't answer correctly. Consistency over availability (the "CP" choice).

**Tests:** `TestNoLeaderWithoutQuorum`, `TestNoCommitWithoutMajority`.

## A bad network

Dropped, delayed, reordered and duplicated messages only slow things down. Raft resends what matters; duplicated or out-of-date messages are recognized by their term and index and ignored.

**Tests:** `TestRandomFaultsNeverBreakSafety`: 50 seeds combining every fault at once, with safety checked after every simulated tick. `TestElectionsSurviveDropsAndDelays`.

## Crash in the middle of writing to disk

A record cut off part-way through, or with a bad checksum at the very end, was never fsynced, so no other node was told about it. On startup it's truncated and the node carries on.

**Test:** `TestTornTailIsTruncatedOnOpen`.

A crash between saving a new snapshot and rewriting the WAL leaves the new snapshot with the old WAL. Replay skips the entries the snapshot covers, so the result is the same as if the rewrite had finished. That one is correct **by construction** rather than tested by injecting a crash at that exact point; [Testing](testing.md#what-isnt-tested) lists it under known gaps.

## Corruption on disk

A bad checksum **followed by more data** can't be a torn write, so the node refuses to start (`ErrCorrupt`) rather than guess. The rest of the cluster carries on. To recover the node, wipe its data directory and restart it: it rejoins empty and the leader sends it a snapshot. That's safe only if the cluster still has a majority of healthy nodes.

**Tests:** `TestCorruptionBeforeTheTailIsAnError`, `TestCorruptSnapshotIsAnError`.

## A disk write fails

If an fsync fails, the node can't promise anything it was about to say. It stops before sending a single message that depended on the failed write, and `keyveed` exits with the error.

**Test:** `TestNodeStopsWhenStorageFails`.

## A reply is lost

The client retries with the same `client_id` and `seq`. If the write was already applied, the server recognizes the duplicate and answers success without applying it again.

**Tests:** `TestRetryOfAnAppliedWriteIsIgnored` (real servers), `TestRetriedWriteIsNotAppliedTwice` and `TestConcurrentRequestsCommittingOutOfOrderBothApply` (state machine).
