package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/cvp2004/keyvee/api"
	"github.com/cvp2004/keyvee/internal/raft"
)

// testSnapshotEvery is small so that tests exercise compaction and
// InstallSnapshot over real HTTP.
const testSnapshotEvery = 16

// testCluster runs real Servers in one process, talking over loopback HTTP.
// Nodes can be killed and restarted while clients use the cluster.
type testCluster struct {
	t     *testing.T
	ids   []string
	addrs map[string]string // fixed: the cluster's membership
	dirs  map[string]string // data directory per node; kept across restarts

	mu      sync.Mutex
	servers map[string]*Server // guarded by mu: live nodes only
	stop    map[string]func() error
}

// startCluster starts n nodes with fast Raft timing.
func startCluster(t *testing.T, n int) *testCluster {
	t.Helper()
	tc := &testCluster{t: t, addrs: map[string]string{}, dirs: map[string]string{},
		servers: map[string]*Server{}, stop: map[string]func() error{}}
	listeners := map[string]net.Listener{}
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("n%d", i)
		ln := listen(t, "localhost:0")
		tc.ids = append(tc.ids, id)
		tc.addrs[id] = ln.Addr().String()
		tc.dirs[id] = t.TempDir()
		listeners[id] = ln
	}
	for _, id := range tc.ids {
		tc.start(id, listeners[id])
	}
	t.Cleanup(tc.stopAll)
	return tc
}

func listen(t *testing.T, addr string) net.Listener {
	t.Helper()
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func (tc *testCluster) start(id string, ln net.Listener) {
	tc.t.Helper()
	s, err := New(Config{ID: id, Peers: tc.addrs, DataDir: tc.dirs[id], Listener: ln,
		TickInterval: 2 * time.Millisecond, SnapshotThreshold: testSnapshotEvery})
	if err != nil {
		tc.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()

	tc.mu.Lock()
	defer tc.mu.Unlock()
	tc.servers[id] = s
	tc.stop[id] = func() error { cancel(); return <-done }
}

// node returns live node id, failing the test if it is down.
func (tc *testCluster) node(id string) *Server {
	tc.t.Helper()
	tc.mu.Lock()
	defer tc.mu.Unlock()
	s, ok := tc.servers[id]
	if !ok {
		tc.t.Fatalf("node %s is down", id)
	}
	return s
}

// live returns the live nodes, in ID order.
func (tc *testCluster) live() []*Server {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	var out []*Server
	for _, id := range tc.ids {
		if s, ok := tc.servers[id]; ok {
			out = append(out, s)
		}
	}
	return out
}

// kill stops node id and waits until it has shut down.
func (tc *testCluster) kill(id string) {
	tc.mu.Lock()
	stop, ok := tc.stop[id]
	delete(tc.servers, id)
	delete(tc.stop, id)
	tc.mu.Unlock()
	if !ok {
		return
	}
	if err := stop(); err != nil {
		tc.t.Errorf("%s Run: %v", id, err)
	}
}

// restart starts node id again on its old address and data directory.
func (tc *testCluster) restart(id string) {
	tc.t.Helper()
	tc.start(id, listen(tc.t, tc.addrs[id]))
}

func (tc *testCluster) stopAll() {
	for _, id := range tc.ids {
		tc.kill(id)
	}
}

// leader waits until some live node reports itself leader and returns its ID.
func (tc *testCluster) leader() string {
	tc.t.Helper()
	id, ok := tc.findLeader(testContext(tc.t))
	if !ok {
		tc.t.Fatal("no leader elected")
	}
	return id
}

// findLeader is leader without failing the test: ok is false if ctx ends or
// every node is down first.
func (tc *testCluster) findLeader(ctx context.Context) (id string, ok bool) {
	for ctx.Err() == nil {
		live := tc.live()
		for _, s := range live {
			if s.node.Status().Role == raft.Leader {
				return s.cfg.ID, true
			}
		}
		if len(live) == 0 {
			break
		}
		select {
		case <-live[0].node.Changed():
		case <-ctx.Done():
		}
	}
	return "", false
}

// do runs op against each live node in turn until one gives a definite
// answer (success or NOT_FOUND), the way a client retries.
func (tc *testCluster) do(ctx context.Context, op func(ctx context.Context, s *Server) error) error {
	var last error
	for ctx.Err() == nil {
		for _, s := range tc.live() {
			attempt, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
			last = op(attempt, s)
			cancel()
			if last == nil || codeOf(last) == api.CodeNotFound {
				return last
			}
		}
	}
	return errors.Join(ctx.Err(), last)
}

func (tc *testCluster) put(ctx context.Context, key, value string) error {
	return tc.do(ctx, func(ctx context.Context, s *Server) error {
		_, err := s.Put(ctx, &api.PutRequest{Key: key, Value: []byte(value)})
		return err
	})
}

func (tc *testCluster) del(ctx context.Context, key string) error {
	return tc.do(ctx, func(ctx context.Context, s *Server) error {
		_, err := s.Delete(ctx, &api.DeleteRequest{Key: key})
		return err
	})
}

func (tc *testCluster) get(ctx context.Context, key string) (string, error) {
	var got string
	err := tc.do(ctx, func(ctx context.Context, s *Server) error {
		resp, err := s.Get(ctx, &api.GetRequest{Key: key})
		if err == nil {
			got = string(resp.Value)
		}
		return err
	})
	return got, err
}

func codeOf(err error) api.Code {
	var apiErr *api.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return ""
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}
