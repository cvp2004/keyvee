package raft

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"
)

// Sender delivers messages to other nodes. Send must not block: it may drop
// a message (Raft retries), but never delay the caller.
type Sender interface {
	Send(m Message)
}

// StateMachine is the application that Node applies committed entries to.
// Node calls it from one goroutine, in log order. An error from any method
// stops the node.
type StateMachine interface {
	// Apply applies one committed entry with non-empty Data.
	Apply(e Entry) error
	// Snapshot captures the state after every entry applied so far and
	// returns a function that encodes it. Node calls Snapshot between
	// applies, so capturing must be cheap; it runs encode on another
	// goroutine, concurrently with later Apply calls, so encode must not
	// read state that Apply changes.
	Snapshot() (encode func() ([]byte, error))
	// Restore replaces the state with a snapshot.
	Restore(data []byte) error
}

// Config configures a Node. Zero durations and tick counts take defaults.
type Config struct {
	ID           string
	Peers        []string // IDs of the other nodes
	Storage      Storage
	Sender       Sender
	StateMachine StateMachine
	Logger       *slog.Logger

	TickInterval   time.Duration // default 50ms
	ElectionTicks  int           // minimum election timeout in ticks; default 10
	HeartbeatTicks int           // default 2

	// SnapshotThreshold is how many applied entries the log may hold before
	// Node snapshots the state machine and compacts the log. Default 10000.
	SnapshotThreshold uint64
}

// Status is a snapshot of a node's view of the cluster.
type Status struct {
	ID          string
	Role        Role
	Term        uint64
	Leader      string // "" if unknown
	CommitIndex uint64
	Applied     uint64
	LastIndex   uint64
}

// Node runs one Raft node: it drives a core with a real clock, sends its
// messages, and applies committed entries to the StateMachine. All methods
// are safe for concurrent use.
type Node struct {
	storage      Storage
	sender       Sender
	sm           StateMachine
	tickInterval time.Duration
	snapEvery    uint64

	mu      sync.Mutex
	c       *core               // guarded by mu
	applied uint64              // guarded by mu: last index the state machine applied
	pending map[uint64]proposal // guarded by mu: proposals waiting to be applied, by index
	changed chan struct{}       // guarded by mu: closed and replaced on every state change
	failed  error               // guarded by mu: set once if saving state fails; the node then stops

	stopped chan struct{} // closed when failed is set

	applyNeeded chan struct{} // buffered 1: wakes the applier
}

// proposal is a Propose call waiting for its entry to be applied.
type proposal struct {
	term uint64
	done chan error // buffered 1
}

// New returns a Node built from cfg. It starts nothing; call Run.
func New(cfg Config) (*Node, error) {
	if cfg.ID == "" || cfg.Storage == nil || cfg.Sender == nil || cfg.StateMachine == nil {
		return nil, errors.New("raft: Config needs ID, Storage, Sender and StateMachine")
	}
	setDefaults(&cfg)
	c := newCore(coreConfig{
		id:             cfg.ID,
		peers:          cfg.Peers,
		electionTicks:  cfg.ElectionTicks,
		heartbeatTicks: cfg.HeartbeatTicks,
		rand:           rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())),
		logger:         cfg.Logger,
	})
	snap, err := c.load(cfg.Storage)
	if err != nil {
		return nil, err
	}
	var applied uint64
	if snap != nil {
		if err := cfg.StateMachine.Restore(snap.Data); err != nil {
			return nil, fmt.Errorf("raft: restore snapshot: %w", err)
		}
		applied = snap.LastIncludedIndex
	}
	return &Node{
		applied:      applied,
		snapEvery:    cfg.SnapshotThreshold,
		storage:      cfg.Storage,
		sender:       cfg.Sender,
		sm:           cfg.StateMachine,
		tickInterval: cfg.TickInterval,
		c:            c,
		pending:      map[uint64]proposal{},
		changed:      make(chan struct{}),
		applyNeeded:  make(chan struct{}, 1),
		stopped:      make(chan struct{}),
	}, nil
}

func setDefaults(cfg *Config) {
	if cfg.TickInterval == 0 {
		cfg.TickInterval = 50 * time.Millisecond
	}
	if cfg.ElectionTicks == 0 {
		cfg.ElectionTicks = 10
	}
	if cfg.HeartbeatTicks == 0 {
		cfg.HeartbeatTicks = 2
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.SnapshotThreshold == 0 {
		cfg.SnapshotThreshold = 10000
	}
}

// Run drives the node until ctx is cancelled (returning nil) or the state
// machine fails (returning its error). Pending proposals then fail with
// ErrStopped.
func (n *Node) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	applyErr := make(chan error, 1)
	go func() { applyErr <- n.runApplier(ctx) }()

	// Tick once now rather than after a full interval, so a lone node is
	// leader by the time Run's caller sends its first request.
	n.update(func(c *core) { c.tick() })
	ticker := time.NewTicker(n.tickInterval)
	defer ticker.Stop()
	var err error
loop:
	for {
		select {
		case <-ticker.C:
			n.update(func(c *core) { c.tick() })
		case err = <-applyErr:
			break loop
		case <-n.stopped:
			cancel()
			err = errors.Join(n.failure(), <-applyErr)
			break loop
		case <-ctx.Done():
			cancel()
			err = <-applyErr
			break loop
		}
	}
	n.failPending()
	return err
}

// Step processes a message from another node.
func (n *Node) Step(m Message) {
	n.update(func(c *core) { c.step(m) })
}

// Propose replicates data and waits until it is applied. It returns
// ErrNotLeader on a follower, ErrDropped if a leader change discarded the
// entry, or ctx's error. After a ctx error the entry may still be applied.
func (n *Node) Propose(ctx context.Context, data []byte) error {
	var (
		p   = proposal{done: make(chan error, 1)}
		err error
	)
	var index uint64
	n.update(func(c *core) {
		index, p.term, err = c.propose(data)
		if err == nil {
			n.pending[index] = p
		}
	})
	if err != nil {
		return err
	}
	select {
	case err := <-p.done:
		return err
	case <-ctx.Done():
		n.mu.Lock()
		delete(n.pending, index)
		n.mu.Unlock()
		return ctx.Err()
	}
}

// Changed returns a channel that is closed at the node's next state change
// (a tick, message, proposal or applied entry). Waiters re-check their
// condition, then call Changed again.
func (n *Node) Changed() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.changed
}

// Status returns the node's current view of the cluster.
func (n *Node) Status() Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	return Status{
		ID:          n.c.id,
		Role:        n.c.role,
		Term:        n.c.currentTerm,
		Leader:      n.c.leader,
		CommitIndex: n.c.commitIndex,
		Applied:     n.applied,
		LastIndex:   n.c.log.lastIndex(),
	}
}

// update runs f on the core under the lock and saves what it changed. Then,
// outside the lock, it sends the core's messages and wakes the applier. If
// saving fails, nothing is sent and the node stops: an unsaved vote or entry
// must never be acknowledged.
func (n *Node) update(f func(c *core)) {
	n.mu.Lock()
	if n.failed != nil {
		n.mu.Unlock()
		return
	}
	f(n.c)
	if err := n.save(); err != nil {
		n.mu.Unlock()
		return
	}
	msgs := n.c.takeMsgs()
	hasCommitted := n.c.commitIndex > n.c.lastApplied
	n.notifyLocked()
	n.mu.Unlock()

	for _, m := range msgs {
		n.sender.Send(m)
	}
	if hasCommitted {
		select {
		case n.applyNeeded <- struct{}{}:
		default: // already woken
		}
	}
}

// notifyLocked wakes everyone waiting on n.changed. Caller must hold n.mu.
func (n *Node) notifyLocked() {
	close(n.changed)
	n.changed = make(chan struct{})
}

// failPending fails every waiting proposal with ErrStopped.
func (n *Node) failPending() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for i, p := range n.pending {
		p.done <- ErrStopped
		delete(n.pending, i)
	}
}

// save writes the core's unsaved records. On failure it marks the node
// failed and wakes Run. Caller must hold n.mu.
func (n *Node) save() error {
	if err := n.c.save(n.storage); err != nil {
		n.failed = fmt.Errorf("raft: save state: %w", err)
		close(n.stopped)
		return n.failed
	}
	return nil
}

func (n *Node) failure() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.failed
}

// ReadIndex returns an index such that, once the state machine has applied
// it (see WaitApplied), reading local state is linearizable. It first
// confirms leadership with a majority (read.go). Followers get ErrNotLeader.
func (n *Node) ReadIndex(ctx context.Context) (uint64, error) {
	err := n.waitFor(ctx, func(c *core) (bool, error) {
		if c.role != Leader {
			return false, ErrNotLeader
		}
		return c.canServeReads(), nil
	})
	if err != nil {
		return 0, err
	}
	var round, index, term uint64
	n.update(func(c *core) {
		if !c.canServeReads() {
			err = ErrNotLeader
			return
		}
		round, index = c.startRead()
		term = c.currentTerm
	})
	if err != nil {
		return 0, err
	}
	err = n.waitFor(ctx, func(c *core) (bool, error) {
		if c.role != Leader || c.currentTerm != term {
			return false, ErrNotLeader
		}
		return c.confirmedRound() >= round, nil
	})
	return index, err
}

// WaitApplied blocks until the state machine has applied index.
func (n *Node) WaitApplied(ctx context.Context, index uint64) error {
	return n.waitFor(ctx, func(*core) (bool, error) { return n.applied >= index, nil })
}

// waitFor blocks until cond reports true or an error, re-checking it under
// n.mu after every state change. The channel is taken under the same lock
// as the check, so no change can slip in between.
func (n *Node) waitFor(ctx context.Context, cond func(c *core) (bool, error)) error {
	for {
		n.mu.Lock()
		ok, err := cond(n.c)
		changed := n.changed
		n.mu.Unlock()
		if err != nil || ok {
			return err
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
