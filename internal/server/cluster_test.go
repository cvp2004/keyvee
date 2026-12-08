package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/cvp2004/keyvee/api"
	"github.com/cvp2004/keyvee/internal/raft"
)

// testSnapshotEvery is small so that tests exercise compaction and
// InstallSnapshot over real HTTP.
const testSnapshotEvery = 16

// testCluster runs real Servers in one process, talking over loopback HTTP.
type testCluster struct {
	t       *testing.T
	ids     []string
	addrs   map[string]string
	dirs    map[string]string  // data directory per node; kept across restarts
	servers map[string]*Server // live nodes only
	stop    map[string]context.CancelFunc
	done    map[string]chan error
}

// startCluster starts n nodes with fast Raft timing.
func startCluster(t *testing.T, n int) *testCluster {
	t.Helper()
	tc := &testCluster{t: t, addrs: map[string]string{}, dirs: map[string]string{}, servers: map[string]*Server{},
		stop: map[string]context.CancelFunc{}, done: map[string]chan error{}}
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
	tc.servers[id], tc.stop[id], tc.done[id] = s, cancel, done
}

// kill stops node id and waits until it has shut down.
func (tc *testCluster) kill(id string) {
	tc.t.Helper()
	tc.stop[id]()
	if err := <-tc.done[id]; err != nil {
		tc.t.Errorf("%s Run: %v", id, err)
	}
	delete(tc.servers, id)
}

// restart starts node id again on its old address and data directory.
func (tc *testCluster) restart(id string) {
	tc.t.Helper()
	tc.start(id, listen(tc.t, tc.addrs[id]))
}

func (tc *testCluster) stopAll() {
	for id := range tc.servers {
		tc.kill(id)
	}
}

// do runs op against each live node in turn until one gives a definite
// answer (success or NOT_FOUND), the way a client retries.
func (tc *testCluster) do(ctx context.Context, op func(ctx context.Context, s *Server) error) error {
	var last error
	for ctx.Err() == nil {
		for _, id := range tc.ids {
			s, ok := tc.servers[id]
			if !ok {
				continue
			}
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
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// leader waits until some live node reports itself leader and returns its ID.
func (tc *testCluster) leader() string {
	tc.t.Helper()
	ctx := testContext(tc.t)
	for ctx.Err() == nil {
		for id, s := range tc.servers {
			if s.node.Status().Role == raft.Leader {
				return id
			}
		}
		select {
		case <-tc.servers[tc.anyLive()].node.Changed():
		case <-ctx.Done():
		}
	}
	tc.t.Fatal("no leader elected")
	return ""
}

func (tc *testCluster) anyLive() string {
	for id := range tc.servers {
		return id
	}
	tc.t.Fatal("no live nodes")
	return ""
}
