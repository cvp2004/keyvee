package raft

import (
	"context"
	"errors"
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
// Node calls it from one goroutine, in log order.
type StateMachine interface {
	// Apply applies one committed entry with non-empty Data. An error
	// stops the node.
	Apply(e Entry) error
}

// Config configures a Node. Zero durations and tick counts take defaults.
type Config struct {
	ID           string
	Peers        []string // IDs of the other nodes
	Sender       Sender
	StateMachine StateMachine
	Logger       *slog.Logger

	TickInterval   time.Duration // default 50ms
	ElectionTicks  int           // minimum election timeout in ticks; default 10
	HeartbeatTicks int           // default 2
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
	sender       Sender
	sm           StateMachine
	tickInterval time.Duration

	mu      sync.Mutex
	c       *core               // guarded by mu
	applied uint64              // guarded by mu: last index the state machine applied
	pending map[uint64]proposal // guarded by mu: proposals waiting to be applied, by index
	changed chan struct{}       // guarded by mu: closed and replaced on every state change

	applyNeeded chan struct{} // buffered 1: wakes the applier
}

// proposal is a Propose call waiting for its entry to be applied.
type proposal struct {
	term uint64
	done chan error // buffered 1
}

// New returns a Node built from cfg. It starts nothing; call Run.
func New(cfg Config) (*Node, error) {
	if cfg.ID == "" || cfg.Sender == nil || cfg.StateMachine == nil {
		return nil, errors.New("raft: Config needs ID, Sender and StateMachine")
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
	return &Node{
		sender:       cfg.Sender,
		sm:           cfg.StateMachine,
		tickInterval: cfg.TickInterval,
		c:            c,
		pending:      map[uint64]proposal{},
		changed:      make(chan struct{}),
		applyNeeded:  make(chan struct{}, 1),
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
}

// Run drives the node until ctx is cancelled (returning nil) or the state
// machine fails (returning its error). Pending proposals then fail with
// ErrStopped.
func (n *Node) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	applyErr := make(chan error, 1)
	go func() { applyErr <- n.runApplier(ctx) }()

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

// update runs f on the core under the lock, then sends the core's messages
// and wakes the applier, both outside the lock.
func (n *Node) update(f func(c *core)) {
	n.mu.Lock()
	f(n.c)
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
