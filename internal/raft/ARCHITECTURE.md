# internal/raft design

## Two layers

| Layer | What it is | Why |
|---|---|---|
| `core` | A deterministic, single-threaded state machine. Input: `tick()`, `step(Message)`, `propose(data)`, `startRead()`, `compact(index, data)`. Output: an outbox of messages, records to save, committed entries. | Whole clusters can be simulated step by step from a seed (`sim_test.go`), with drops, delays, partitions and crashes, and replayed exactly when a test fails. |
| `Node` | The live wrapper. A ticker drives `tick`; a mutex serializes calls; `update` saves then sends; one applier goroutine feeds the `StateMachine`. | Keeps goroutines, clocks and I/O out of the consensus logic. |

## Files

| File | Contents |
|---|---|
| `types.go` | `Role`, `MessageType`, `Entry`, `Snapshot`, `Message` |
| `log.go` | `raftLog`: entries behind a sentinel holding the snapshot's last index and term |
| `core.go` | `core` state, `tick`, `step`, role transitions, `propose`, `takeCommitted`, `load` |
| `election.go` | `campaign`, `RequestVote` (§5.2, §5.4.1) |
| `replication.go` | `AppendEntries`, `ConflictIndex` back-off, `maybeCommit` (§5.3, §5.4.2) |
| `snapshot.go` | `compact`, `InstallSnapshot` (§7) |
| `read.go` | ReadIndex (dissertation §6.4) |
| `persist.go` | `Storage` interface, record encoding, `save`, `restore` |
| `node.go` | `Node` API: `Run`, `Step`, `Propose`, `ReadIndex`, `WaitApplied`, `Status`, `Changed` |
| `apply.go` | Applier goroutine: apply entries, install snapshots, take snapshots |

## Order of operations in `Node.update`

```
lock → call core → core.save(storage) → take outbox → notify waiters → unlock → send messages → wake applier
```

If `save` fails, nothing is sent and `Run` returns the error. Raft's safety depends on this order: a vote or an acknowledged entry that wasn't saved could be forgotten after a crash. One `update` does one `Append`, so a batch of changes costs one fsync.

## Persistence

| What | Where | When |
|---|---|---|
| `currentTerm`, `votedFor` | WAL record `1 \| term \| votedFor` | Whenever either changes |
| Log entry | WAL record `2 \| index \| term \| data` | When appended |
| Snapshot | Snapshot file: `lastIncludedIndex \| lastIncludedTerm \| data` | On compaction or `InstallSnapshot` |

- **Replay:** records apply in order. An entry replaces any entry at its index or later, which reproduces truncations without rewriting the WAL. Entries the snapshot already covers are skipped.
- **Compaction:** save the snapshot first, then `Rewrite` the WAL with the hard state and the remaining entries. A crash in between leaves the new snapshot plus the old WAL, which replays correctly.
- `commitIndex` and `lastApplied` aren't saved (Figure 2 calls them volatile). After a restart the state machine starts from the snapshot, and the rest is re-applied once the leader re-announces the commit index.

## Snapshots

- The applier takes one every `SnapshotThreshold` applied entries in two phases. `StateMachine.Snapshot` captures the state between two applies, so it matches `applied` exactly; the encode function it returns runs on its own goroutine while applying continues. When it finishes, the applier compacts the log at the captured index (ignored if an `InstallSnapshot` has moved past it). At most one encode runs at a time; `runApplier` waits for it before returning.
- A leader whose `nextIndex[p]` falls behind its log sends `InstallSnapshot`. While one is in flight (up to `electionTicks`), `p` gets plain heartbeats, so its timer keeps resetting without the snapshot being resent.
- A follower keeps the entries after the snapshot if its log agrees at `lastIncludedIndex` (§7), and discards its log otherwise.
- Proposals that a snapshot covers resolve with `ErrDropped`: the node can't tell whether they were applied.
- Installing a snapshot from the leader must wake the applier even when no entry follows it: `core.hasWorkToApply` counts a pending snapshot, not just `commitIndex > lastApplied` (installing moves `lastApplied` up to `commitIndex`).

## ReadIndex

1. Wait until the leader has committed an entry of its own term (the no-op it appends on election).
2. `readIndex := commitIndex`; `readRound++`; send AppendEntries tagged with the round.
3. When a majority, self included, has echoed a round ≥ ours, the node was still leader when the read began.
4. `WaitApplied(readIndex)`, then read the state machine.

Any AppendEntries reply in the current term counts as an ack, including a rejection.

## Check-quorum

Once per election timeout, a leader counts the peers that replied since the last check. With fewer than a majority, itself included, it steps down (dissertation §6.2). Without this, a leader cut off from the majority would keep accepting writes that can never commit, and clients would only learn by timing out.

## Known limits

- **No pre-vote.** A node that rejoins after a partition with a higher term forces one extra election. Check-quorum doesn't prevent that; pre-vote would.
- **Fixed membership.** The node set is fixed at startup.
- **Snapshots travel in one message.** That's fine for this project's sizes; there is no chunking.
- **Saving a snapshot still holds `Node.mu`.** Encoding is off the applier, but the snapshot file write and WAL rewrite happen inside `Node.update`, like every other save.

## Fault-injection simulator (`sim_test.go`, `fault_test.go`)

| Fault | Knob |
|---|---|
| Lost messages | `dropRate` |
| Duplicated messages | `dupRate` |
| Delayed and reordered messages | `maxDelay` |
| Partitions (symmetric) | `partition(groups...)`, `heal()` |
| One-way link cuts | `blocked[{from, to}]` |
| Crash and restart from saved state | `crash(id)`, `restart(id)` |
| Log compaction and InstallSnapshot | `snapshotEvery` |

After **every** tick and delivery the simulator checks:
- **Election safety:** at most one leader per term.
- **State machine safety:** no two nodes apply different entries at one index, and each node applies in index order.

At the end, a healed cluster must accept a write and every node must have applied the same sequence. Randomized tests loop over seeds; `KEYVEE_SEED=<n> go test ./internal/raft -run <Test> -v` replays one seed exactly.
