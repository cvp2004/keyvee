package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/cvp2004/keyvee/internal/kv"
	"github.com/cvp2004/keyvee/internal/raft"
	"github.com/cvp2004/keyvee/internal/storage"
	"github.com/cvp2004/keyvee/internal/transport"
)

// Config is everything needed to build a node.
type Config struct {
	// ID names this node. It must be a key of Peers.
	ID string
	// Peers maps every node's ID, this one's included, to the host:port it
	// serves clients and peers on.
	Peers map[string]string
	// DataDir holds this node's write-ahead log and snapshot. Created if
	// missing. Restarting with the same DataDir recovers the node's state.
	DataDir string
	// Listener, if set, is used instead of listening on Peers[ID]. Tests
	// pass a listener on port 0.
	Listener net.Listener
	// Logger receives role changes and errors. Nil discards them.
	Logger *slog.Logger

	// Raft timing. Zero values take the raft package defaults.
	TickInterval   time.Duration
	ElectionTicks  int
	HeartbeatTicks int
	// SnapshotThreshold: applied entries kept in the log before compaction.
	SnapshotThreshold uint64
}

// Server is one keyvee node. It implements api.KV.
type Server struct {
	cfg   Config
	disk  *storage.Disk
	store *kv.Store
	node  *raft.Node
	peers *transport.Peers
	fwd   *transport.Forwarder // sends client requests on to the leader when this node follows
	ln    net.Listener
}

// New builds a Server from cfg and claims its address, but starts nothing;
// call Run. It claims the address before opening DataDir, so a second copy
// of a running node fails without touching that node's files.
func New(cfg Config) (s *Server, err error) {
	if _, ok := cfg.Peers[cfg.ID]; !ok {
		return nil, fmt.Errorf("server: ID %q is not in Peers", cfg.ID)
	}
	if cfg.DataDir == "" {
		return nil, errors.New("server: DataDir is required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	ln, err := claimAddress(cfg)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = ln.Close()
		}
	}()
	disk, err := storage.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	others := map[string]string{}
	var otherIDs []string
	for id, addr := range cfg.Peers {
		if id != cfg.ID {
			others[id] = addr
			otherIDs = append(otherIDs, id)
		}
	}
	s = &Server{cfg: cfg, disk: disk, store: kv.New(), peers: transport.NewPeers(others), fwd: transport.NewForwarder(), ln: ln}
	node, err := raft.New(raft.Config{
		ID:                cfg.ID,
		Peers:             otherIDs,
		Storage:           disk,
		Sender:            s.peers,
		StateMachine:      stateMachine{s.store},
		Logger:            cfg.Logger.With("node", cfg.ID),
		TickInterval:      cfg.TickInterval,
		ElectionTicks:     cfg.ElectionTicks,
		HeartbeatTicks:    cfg.HeartbeatTicks,
		SnapshotThreshold: cfg.SnapshotThreshold,
	})
	if err != nil {
		_ = disk.Close()
		return nil, err
	}
	s.node = node
	return s, nil
}

// Run starts the node's components and blocks until ctx is cancelled or one
// of them fails. It stops them all and closes the data directory before
// returning; a Server can't be run twice.
func (s *Server) Run(ctx context.Context) (err error) {
	defer func() { err = errors.Join(err, s.disk.Close()) }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)
	fail := func(err error) {
		if err != nil {
			errOnce.Do(func() { firstErr = err })
		}
		cancel()
	}
	wg.Go(func() { s.peers.Run(ctx) })
	wg.Go(func() { fail(s.node.Run(ctx)) })
	wg.Go(func() { fail(transport.Serve(ctx, s.ln, transport.NewHandler(s, s.node, leaderOnly{s}))) })
	wg.Wait()
	return firstErr
}

// claimAddress returns cfg.Listener, or a new listener on this node's address.
func claimAddress(cfg Config) (net.Listener, error) {
	if cfg.Listener != nil {
		return cfg.Listener, nil
	}
	ln, err := new(net.ListenConfig).Listen(context.Background(), "tcp", cfg.Peers[cfg.ID])
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	return ln, nil
}

// stateMachine applies committed log entries to the kv store.
type stateMachine struct {
	store *kv.Store
}

func (m stateMachine) Apply(e raft.Entry) error {
	c, err := kv.DecodeCommand(e.Data)
	if err != nil {
		return err
	}
	return m.store.Apply(c)
}

func (m stateMachine) Snapshot() func() ([]byte, error) { return m.store.Snapshot() }
func (m stateMachine) Restore(data []byte) error        { return m.store.Restore(data) }

// errNoLeader is reported when no node is known to lead.
var errNoLeader = errors.New("no leader elected yet")
