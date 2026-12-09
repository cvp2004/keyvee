package raft

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

// chanNet delivers messages between in-process Nodes, each on its own
// goroutine, and can cut a node off.
type chanNet struct {
	mu    sync.Mutex
	nodes map[string]*Node // guarded by mu
	cut   map[string]bool  // guarded by mu
	wg    sync.WaitGroup
}

type netSender struct {
	net *chanNet
}

func (s netSender) Send(m Message) {
	s.net.mu.Lock()
	dst, ok := s.net.nodes[m.To]
	blocked := s.net.cut[m.From] || s.net.cut[m.To]
	s.net.mu.Unlock()
	if ok && !blocked {
		s.net.wg.Go(func() { dst.Step(m) })
	}
}

// recorder is a StateMachine that remembers what it applied.
type recorder struct {
	mu   sync.Mutex
	data []string // guarded by mu
}

func (r *recorder) Snapshot() func() ([]byte, error) {
	r.mu.Lock()
	data := slices.Clone(r.data)
	r.mu.Unlock()
	return func() ([]byte, error) { return json.Marshal(data) }
}

func (r *recorder) Restore(data []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return json.Unmarshal(data, &r.data)
}

func (r *recorder) Apply(e Entry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data = append(r.data, string(e.Data))
	return nil
}

func (r *recorder) applied() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.data)
}

type liveCluster struct {
	net   *chanNet
	ids   []string
	nodes map[string]*Node
	sms   map[string]*recorder
}

func startCluster(t *testing.T, n int) *liveCluster {
	t.Helper()
	cl := &liveCluster{net: &chanNet{nodes: map[string]*Node{}, cut: map[string]bool{}},
		nodes: map[string]*Node{}, sms: map[string]*recorder{}}
	for i := 1; i <= n; i++ {
		cl.ids = append(cl.ids, fmt.Sprintf("n%d", i))
	}
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	for _, id := range cl.ids {
		cl.sms[id] = &recorder{}
		node, err := New(Config{
			ID:           id,
			Storage:      &memStorage{},
			Peers:        slices.DeleteFunc(slices.Clone(cl.ids), func(p string) bool { return p == id }),
			Sender:       netSender{cl.net},
			StateMachine: cl.sms[id],
			TickInterval: time.Millisecond,
		})
		if err != nil {
			t.Fatal(err)
		}
		cl.nodes[id] = node
		cl.net.nodes[id] = node
		running.Go(func() {
			if err := node.Run(ctx); err != nil {
				t.Errorf("%s Run: %v", id, err)
			}
		})
	}
	t.Cleanup(func() { cancel(); running.Wait(); cl.net.wg.Wait() })
	return cl
}

// propose keeps offering data to every node until one leader applies it.
func (cl *liveCluster) propose(ctx context.Context, data string) (string, error) {
	for ctx.Err() == nil {
		for _, id := range cl.ids {
			attempt, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
			err := cl.nodes[id].Propose(attempt, []byte(data))
			cancel()
			if err == nil {
				return id, nil
			}
		}
	}
	return "", ctx.Err()
}

// waitFor blocks until cond holds for node n, re-checking on every change.
func waitFor(ctx context.Context, n *Node, cond func(*Node) bool) error {
	for {
		n.mu.Lock()
		changed := n.changed
		n.mu.Unlock()
		if cond(n) {
			return nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func TestNodesReplicateAndApplyProposals(t *testing.T) {
	cl := startCluster(t, 3)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	var want []string
	for i := range 20 {
		want = append(want, fmt.Sprint(i))
		if _, err := cl.propose(ctx, want[i]); err != nil {
			t.Fatalf("propose %d: %v", i, err)
		}
	}
	for _, id := range cl.ids {
		err := waitFor(ctx, cl.nodes[id], func(*Node) bool { return len(cl.sms[id].applied()) == len(want) })
		if err != nil || !slices.Equal(cl.sms[id].applied(), want) {
			t.Fatalf("%s applied %v, want %v (%v)", id, cl.sms[id].applied(), want, err)
		}
	}
}

func TestProposeOnFollowerReturnsErrNotLeader(t *testing.T) {
	cl := startCluster(t, 3)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	leader, err := cl.propose(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range cl.ids {
		if id == leader {
			continue
		}
		if err := cl.nodes[id].Propose(ctx, []byte("y")); !errors.Is(err, ErrNotLeader) {
			t.Fatalf("%s Propose error = %v, want ErrNotLeader", id, err)
		}
	}
}

func TestNewLeaderTakesOverWhenLeaderIsCutOff(t *testing.T) {
	cl := startCluster(t, 3)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	old, err := cl.propose(ctx, "before")
	if err != nil {
		t.Fatal(err)
	}

	cl.net.mu.Lock()
	cl.net.cut[old] = true
	cl.net.mu.Unlock()

	newLeader, err := cl.propose(ctx, "after")
	if err != nil || newLeader == old {
		t.Fatalf("propose after cutting %s: leader %s, err %v", old, newLeader, err)
	}
}

func TestNodeStopsWhenStorageFails(t *testing.T) {
	disk := &memStorage{}
	n, err := New(Config{ID: "n1", Storage: disk, Sender: netSender{&chanNet{}},
		StateMachine: &recorder{}, TickInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	disk.failAppends(errors.New("disk full"))

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := n.Run(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("Run = %v (ctx %v), want a storage error before the deadline", err, ctx.Err())
	}
}

func TestNodeSnapshotsAndRestartsFromSnapshot(t *testing.T) {
	disk, sm := &memStorage{}, &recorder{}
	cfg := Config{ID: "n1", Storage: disk, Sender: netSender{&chanNet{}}, StateMachine: sm,
		TickInterval: time.Millisecond, SnapshotThreshold: 5}
	n, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- n.Run(ctx) }()
	if err := n.waitFor(ctx, func(c *core) (bool, error) { return c.role == Leader, nil }); err != nil {
		t.Fatal(err)
	}
	for i := range 23 {
		if err := n.Propose(t.Context(), fmt.Appendf(nil, "%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	// Snapshots are encoded in the background; wait for one at index 20 or later.
	if err := n.waitFor(ctx, func(c *core) (bool, error) { return c.log.entries[0].Index >= 20, nil }); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if snap, _ := disk.Snapshot(); snap == nil {
		t.Fatal("no snapshot was saved")
	}

	cfg.StateMachine = &recorder{}
	if _, err := New(cfg); err != nil {
		t.Fatal(err)
	}
	// Index 1 is the leader's no-op, so a snapshot at index 20 or later holds
	// at least 19 values.
	if got := len(cfg.StateMachine.(*recorder).applied()); got < 19 {
		t.Fatalf("restored state machine has %d values, want at least 19 from the snapshot", got)
	}
}

// gatedSnapshots is a recorder whose snapshots don't finish encoding until
// release is closed.
type gatedSnapshots struct {
	recorder
	release chan struct{}
}

func (g *gatedSnapshots) Snapshot() func() ([]byte, error) {
	encode := g.recorder.Snapshot()
	return func() ([]byte, error) {
		<-g.release
		return encode()
	}
}

func TestEntriesKeepApplyingWhileASnapshotEncodes(t *testing.T) {
	sm := &gatedSnapshots{release: make(chan struct{})}
	n, err := New(Config{ID: "n1", Storage: &memStorage{}, Sender: netSender{&chanNet{}},
		StateMachine: sm, TickInterval: time.Millisecond, SnapshotThreshold: 5})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- n.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	if err := n.waitFor(ctx, func(c *core) (bool, error) { return c.role == Leader, nil }); err != nil {
		t.Fatal(err)
	}

	// The snapshot due after entry 5 can't finish, yet every Propose (which
	// waits for its entry to be applied) still returns.
	for i := range 12 {
		if err := n.Propose(ctx, fmt.Appendf(nil, "%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if got := n.Status(); got.Applied != 13 { // the no-op plus 12 entries
		t.Fatalf("applied = %d, want 13", got.Applied)
	}
	n.mu.Lock()
	compacted := n.c.log.entries[0].Index
	n.mu.Unlock()
	if compacted != 0 {
		t.Fatalf("log compacted to %d while the snapshot was still encoding", compacted)
	}

	close(sm.release)
	if err := n.waitFor(ctx, func(c *core) (bool, error) { return c.log.entries[0].Index > 0, nil }); err != nil {
		t.Fatal(err)
	}
}

// A snapshot from the leader must reach the state machine even when no new
// entry follows it: installing it alone must wake the applier.
func TestInstalledSnapshotIsAppliedWithoutLaterEntries(t *testing.T) {
	sm := &recorder{}
	n, err := New(Config{ID: "n1", Peers: []string{"n2"}, Storage: &memStorage{},
		Sender: netSender{&chanNet{}}, StateMachine: sm, TickInterval: time.Millisecond, ElectionTicks: 10_000})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- n.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()

	data, _ := json.Marshal([]string{"from the snapshot"})
	n.Step(Message{Type: MsgInstallSnapshot, From: "n2", To: "n1", Term: 1,
		Snapshot: &Snapshot{LastIncludedIndex: 5, LastIncludedTerm: 1, Data: data}})
	if err := n.WaitApplied(ctx, 5); err != nil {
		t.Fatalf("snapshot at index 5 was never applied: %v", err)
	}
	if got := sm.applied(); !slices.Equal(got, []string{"from the snapshot"}) {
		t.Fatalf("state machine = %v, want the snapshot's data", got)
	}
}
