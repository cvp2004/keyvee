---
title: Leader election
parent: How it works
nav_order: 1
permalink: /how-it-works/elections/
---

# Leader election
{: .no_toc }

1. TOC
{:toc}

---

## Terms

Time in Raft is divided into numbered **terms**. Each term starts with an election and has at most one leader. Every message carries the sender's term, and two rules keep everyone in step:

- A node that sees a **higher** term adopts it at once and becomes a follower.
- A node ignores or rejects messages from a **lower** term. Its reply carries its own, higher term, so the stale sender learns it is out of date and steps down.

## Becoming a candidate

A follower expects to hear from the leader regularly (heartbeats every 2 ticks). If it hears nothing for its **election timeout**, it assumes the leader is gone. It then:

1. increments its term,
2. votes for itself,
3. asks everyone else for a vote (`RequestVote`).

The timeout is **randomized**: between 10 and 20 ticks of 50ms, so 0.5–1s. If every follower timed out at the same moment, they'd all vote for themselves and nobody would win. With random timeouts, usually one node wakes up first and wins before the others start.

```mermaid
stateDiagram-v2
    [*] --> Follower
    Follower --> Candidate: election timeout
    Candidate --> Candidate: split vote, new timeout
    Candidate --> Leader: votes from a majority
    Candidate --> Follower: sees current leader or higher term
    Leader --> Follower: sees higher term
    Leader --> Follower: no quorum for a whole timeout (check-quorum)
```

## Who gets a vote

A node grants **at most one vote per term**, and only to a candidate whose log is **at least as up-to-date** as its own: the last entry's term is higher, or the terms are equal and the log is at least as long. This **election restriction** (§5.4.1 of the paper) is what makes leader changes safe. A committed entry is on a majority of nodes, any winner needs votes from a majority, and the two majorities overlap. So no node missing a committed entry can win.

The vote is written to disk before it is granted. If a node voted, crashed and forgot, it could vote again in the same term and help elect two leaders. A test (`TestRestartedNodeDoesNotVoteTwiceInATerm`) checks exactly that.

## The first thing a new leader does

A new leader appends an empty **no-op entry** in its own term and replicates it. Raft only lets a leader count replicas for entries of its **current** term (§5.4.2). Committing the no-op therefore also commits everything before it, which settles any writes left half-finished by the previous leader. ReadIndex relies on this too ([Reads and writes](reads-and-writes.md)).

## Check-quorum: stepping down

A leader on the wrong side of a network partition can't commit anything, but nothing in basic Raft tells it so. It would keep accepting writes that just time out. keyvee adds **check-quorum** (dissertation §6.2): once per election timeout, the leader counts the followers that replied. Fewer than a majority, itself included, and it steps down. Clients then get a quick `UNAVAILABLE` and move on to the real leader.

## A lone node

A one-node cluster needs no votes, so it makes itself leader on its first tick instead of waiting out a timeout. Without that, every restart of a single-node setup would refuse requests for up to a second.

## What isn't here: pre-vote

When a partitioned node rejoins, it often has a higher term (it kept starting elections nobody answered). Its messages make the healthy leader step down, costing one extra election. **Pre-vote** (asking "would you vote for me?" before incrementing the term) avoids that. keyvee doesn't implement it: the cost is one brief election, and the [decision log](../decisions.md) records the trade-off.
