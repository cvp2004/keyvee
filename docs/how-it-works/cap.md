---
title: Consistency vs availability (CAP)
parent: How it works
nav_order: 5
permalink: /how-it-works/cap/
---

# Consistency vs availability (CAP)
{: .no_toc }

1. TOC
{:toc}

---

## keyvee is CP

The CAP theorem says that when the network **partitions** (nodes can't all reach each other), a store must choose: keep **consistency** (every read sees the latest acknowledged write) or keep **availability** (every node that's up answers). Partitions happen whatever you do, so the real choice is C or A.

keyvee chooses **consistency**. During a partition, only a side with a majority of the nodes keeps answering.

## What happens in a partition

| Side | Nodes (of 3) | Behaviour |
|---|---|---|
| Majority | 2 | Keeps working: elects a leader if it lacks one, commits writes, serves reads |
| Minority | 1 | **Answers nothing.** Writes need a majority to commit. Reads need a majority to confirm the leader is current ([ReadIndex](reads-and-writes.md#readindex)). A leader stuck here steps down ([check-quorum](elections.md#check-quorum-stepping-down)). Clients get `UNAVAILABLE` or time out. |

When the partition heals, the minority node catches up from the leader ([Log replication](replication.md)) and serves again. Nothing it acknowledged is lost, because it acknowledged nothing on its own.

You can watch this happen: [Lose the majority](../user-guide/cluster.md#5-lose-the-majority) in the cluster guide.

## Why consistency

A node that answered from its own copy during a partition could return stale data, or accept writes the majority side never sees. keyvee promises **linearizability**: once a write is acknowledged, every later read on any node sees it. That promise rules out answering without a majority.

## What it costs

| Cost | When | Size |
|---|---|---|
| No writes or reads during an election | A leader fails | An election timeout (500 ms minimum, randomized), so about a second |
| No service at all without a majority | More than ⌊(n−1)/2⌋ nodes down or cut off | Until enough nodes return. Three nodes tolerate 1 failure; five tolerate 2. |
| A slower write | Always | The leader waits for a majority to fsync the entry |
| A slower read | Always | One extra round trip to a majority (ReadIndex), plus one to the leader when a follower serves it |

The last two show that the trade isn't only about partitions: even when the network is healthy, keyvee pays latency for consistency. (The PACELC model names this: under a **P**artition choose **A** or **C**, **E**lse choose **L**atency or **C**onsistency. keyvee is PC/EC.)

## The other choice

AP stores (Cassandra and DynamoDB-style systems, for example) let every node keep answering during a partition. Copies may disagree for a while and are reconciled later, with rules like last-write-wins. That suits workloads that prefer an answer to a correct one. keyvee is a learning project about consensus, so it takes the side consensus is for. The [decision log](../decisions.md#consistency-over-availability) records the choice.
