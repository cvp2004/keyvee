package raft

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
)

// coreConfig configures a core.
type coreConfig struct {
	id             string
	peers          []string // IDs of the other nodes
	electionTicks  int      // minimum election timeout; the actual one is randomized up to 2x
	heartbeatTicks int
	rand           *rand.Rand
	logger         *slog.Logger
}

// core is the Raft state machine for one node. It is deterministic and
// single-threaded: callers feed it ticks and messages, and collect the
// messages it wants sent from msgs. It does no I/O and starts no goroutines,
// so tests can run whole clusters step by step.
type core struct {
	id     string
	peers  []string
	rand   *rand.Rand
	logger *slog.Logger

	electionTicks  int
	heartbeatTicks int

	// Persistent state (Figure 2).
	currentTerm uint64
	votedFor    string
	log         *raftLog

	// Volatile state.
	role             Role
	leader           string // ID of the leader of currentTerm, or "" if unknown
	electionElapsed  int
	electionTimeout  int // randomized in [electionTicks, 2*electionTicks)
	heartbeatElapsed int
	votes            map[string]bool // candidate only: who granted us a vote

	commitIndex uint64 // highest index known to be committed
	lastApplied uint64 // highest index handed to the application by takeCommitted

	// Leader only (Figure 2), reset on election.
	nextIndex  map[string]uint64
	matchIndex map[string]uint64
	acks       map[string]uint64 // highest ReadIndex round each peer echoed
	readRound  uint64            // current ReadIndex round (read.go)
	// recentlyActive marks peers that replied since the last checkQuorum.
	recentlyActive map[string]bool

	msgs []Message // outbox: to be sent by the caller

	// Changes to save before the outbox is sent (see persist.go).
	hardStateChanged bool
	unsavedEntries   []Entry
	unsavedSnapshot  bool // snapshot changed: save it, then rewrite the WAL

	// Snapshot state (snapshot.go). The log's sentinel holds its index and term.
	snapshot         []byte         // latest snapshot data, sent to lagging followers
	snapshotToApply  bool           // an installed snapshot awaits the applier
	snapshotInFlight map[string]int // leader: ticks before resending a snapshot to a peer
}

func newCore(cfg coreConfig) *core {
	c := &core{
		id:             cfg.id,
		peers:          cfg.peers,
		rand:           cfg.rand,
		logger:         cfg.logger,
		electionTicks:  cfg.electionTicks,
		heartbeatTicks: cfg.heartbeatTicks,
		log:            newLog(),
	}
	c.resetElectionTimer()
	return c
}

// load restores saved state from st. It returns the saved snapshot, which
// the state machine must restore before applying anything, or nil.
func (c *core) load(st Storage) (*Snapshot, error) {
	snap, err := loadSnapshot(st)
	if err != nil {
		return nil, err
	}
	if snap != nil {
		c.log.reset(snap.LastIncludedIndex, snap.LastIncludedTerm)
		c.snapshot = snap.Data
		c.commitIndex = snap.LastIncludedIndex
		c.lastApplied = snap.LastIncludedIndex
	}
	records, err := st.Records()
	if err != nil {
		return nil, fmt.Errorf("raft: load wal: %w", err)
	}
	return snap, c.restore(records)
}

// tick advances the logical clock by one tick.
func (c *core) tick() {
	if len(c.peers) == 0 && c.role != Leader {
		// A lone node needs no votes; don't make clients wait a timeout.
		c.campaign()
		return
	}
	if c.role == Leader {
		c.tickLeader()
		return
	}
	c.electionElapsed++
	if c.electionElapsed >= c.electionTimeout {
		c.campaign()
	}
}

// tickLeader sends heartbeats and, once per election timeout, checks that
// a majority is still reachable.
func (c *core) tickLeader() {
	for p, ticks := range c.snapshotInFlight {
		c.snapshotInFlight[p] = max(ticks-1, 0)
	}
	c.electionElapsed++
	if c.electionElapsed >= c.electionTicks {
		c.electionElapsed = 0
		if !c.checkQuorum() {
			return
		}
	}
	c.heartbeatElapsed++
	if c.heartbeatElapsed >= c.heartbeatTicks {
		c.heartbeatElapsed = 0
		c.broadcastAppend()
	}
}

// checkQuorum steps down if fewer than a majority of nodes replied during the
// last election timeout (dissertation §6.2). A leader cut off from the
// majority then stops accepting requests it can't complete, and clients move
// on at once. It reports whether this node is still leader.
func (c *core) checkQuorum() bool {
	active := 1
	for _, p := range c.peers {
		if c.recentlyActive[p] {
			active++
		}
	}
	clear(c.recentlyActive)
	if active >= c.quorum() {
		return true
	}
	c.logger.Info("stepping down: no quorum", "term", c.currentTerm)
	c.becomeFollower(c.currentTerm, "")
	return false
}

// step processes one message from a peer.
func (c *core) step(m Message) {
	if !c.isPeer(m.From) {
		return
	}
	if m.Term > c.currentTerm {
		// §5.1: a higher term always wins. Only an AppendEntries names the leader.
		leader := ""
		if m.Type == MsgAppendEntries || m.Type == MsgInstallSnapshot {
			leader = m.From
		}
		c.becomeFollower(m.Term, leader)
	}
	if m.Term < c.currentTerm {
		c.rejectStale(m)
		return
	}
	switch m.Type {
	case MsgRequestVote:
		c.handleRequestVote(m)
	case MsgRequestVoteReply:
		c.handleVoteReply(m)
	case MsgAppendEntries:
		c.handleAppendEntries(m)
	case MsgAppendEntriesReply:
		c.handleAppendReply(m)
	case MsgInstallSnapshot:
		c.handleInstallSnapshot(m)
	}
}

// rejectStale answers a request from an older term, so its sender learns
// the current term and steps down (§5.1). Stale replies are dropped.
func (c *core) rejectStale(m Message) {
	switch m.Type {
	case MsgRequestVote:
		c.send(Message{Type: MsgRequestVoteReply, To: m.From})
	case MsgAppendEntries, MsgInstallSnapshot:
		c.send(Message{Type: MsgAppendEntriesReply, To: m.From})
	}
}

func (c *core) becomeFollower(term uint64, leader string) {
	if term > c.currentTerm {
		c.currentTerm = term
		c.votedFor = ""
		c.markHardStateChanged()
	}
	if c.role != Follower {
		c.logger.Info("became follower", "term", term)
	}
	c.role = Follower
	c.leader = leader
	c.resetElectionTimer()
}

func (c *core) becomeLeader() {
	c.logger.Info("became leader", "term", c.currentTerm)
	c.role = Leader
	c.leader = c.id
	c.heartbeatElapsed = 0
	c.nextIndex = map[string]uint64{}
	c.matchIndex = map[string]uint64{}
	c.acks = map[string]uint64{}
	c.snapshotInFlight = map[string]int{}
	c.recentlyActive = map[string]bool{}
	c.electionElapsed = 0
	for _, p := range c.peers {
		c.nextIndex[p] = c.log.lastIndex() + 1
		c.matchIndex[p] = 0
	}
	// §5.4.2, §8: a leader can only count replicas for entries of its own
	// term, so it commits a no-op to commit everything before it.
	c.appendEntries(Entry{Index: c.log.lastIndex() + 1, Term: c.currentTerm})
	c.broadcastAppend()
	c.maybeCommit()
}

func (c *core) resetElectionTimer() {
	c.electionElapsed = 0
	c.electionTimeout = c.electionTicks + c.rand.IntN(c.electionTicks)
}

// send queues m for delivery, stamped with this node's ID and term.
func (c *core) send(m Message) {
	m.From = c.id
	m.Term = c.currentTerm
	c.msgs = append(c.msgs, m)
}

// takeMsgs returns and clears the outbox.
func (c *core) takeMsgs() []Message {
	msgs := c.msgs
	c.msgs = nil
	return msgs
}

func (c *core) isPeer(id string) bool {
	for _, p := range c.peers {
		if p == id {
			return true
		}
	}
	return false
}

// quorum is the number of nodes, this one included, that form a majority.
func (c *core) quorum() int { return (len(c.peers)+1)/2 + 1 }

// propose appends data to the log as a new entry and starts replicating it.
// It returns the entry's index and term, or ErrNotLeader.
func (c *core) propose(data []byte) (index, term uint64, err error) {
	if c.role != Leader {
		return 0, 0, ErrNotLeader
	}
	e := Entry{Index: c.log.lastIndex() + 1, Term: c.currentTerm, Data: data}
	c.appendEntries(e)
	c.broadcastAppend()
	c.maybeCommit()
	return e.Index, e.Term, nil
}

// hasWorkToApply reports whether takeCommitted would return anything: new
// committed entries, or a snapshot from the leader. A snapshot alone must
// count, because installing one moves lastApplied up to commitIndex, so
// comparing those two misses it.
func (c *core) hasWorkToApply() bool {
	return c.commitIndex > c.lastApplied || c.snapshotToApply
}

// takeCommitted returns what the state machine must apply next, in order: an
// installed snapshot (or nil), then the entries committed since the last
// call. It marks them applied.
func (c *core) takeCommitted() (*Snapshot, []Entry) {
	var snap *Snapshot
	if c.snapshotToApply {
		snap = &Snapshot{LastIncludedIndex: c.log.entries[0].Index, LastIncludedTerm: c.log.entries[0].Term, Data: c.snapshot}
		c.snapshotToApply = false
	}
	if c.commitIndex <= c.lastApplied {
		return snap, nil
	}
	entries := c.log.slice(c.lastApplied+1, int(c.commitIndex-c.lastApplied))
	c.lastApplied = c.commitIndex
	return snap, entries
}
