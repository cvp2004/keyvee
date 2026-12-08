package server

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/cvp2004/keyvee/api"
)

// chaos runs concurrent clients against a cluster while crashing nodes.
type chaos struct {
	tc      *testCluster
	h       *history
	opsDone chan struct{} // one send per finished operation (dropped if full)
}

// TestLinearizableUnderLeaderCrashes runs concurrent clients against a real
// 3-node cluster while the test repeatedly kills the leader (and sometimes
// the whole cluster) and restarts it from its data directory. Every
// completed operation is recorded, and the history must be linearizable.
func TestLinearizableUnderLeaderCrashes(t *testing.T) {
	if testing.Short() {
		t.Skip("chaos test")
	}
	ctx := testContext(t)
	c := &chaos{tc: startCluster(t, 3), h: &history{}, opsDone: make(chan struct{}, 64)}
	var clients sync.WaitGroup
	for id := range 4 {
		clients.Go(func() { c.runClient(ctx, id) })
	}
	stopped := make(chan struct{})
	go func() { clients.Wait(); close(stopped) }()

	crashes := c.crashEvery(ctx, 12, stopped)
	if crashes < 3 {
		t.Fatalf("only %d crashes happened; the test proved little", crashes)
	}
	if err := checkLinearizable(c.h.ops); err != nil {
		for _, o := range sortedByCall(c.h.ops) {
			t.Logf("%+v", o)
		}
		t.Fatal(err)
	}
	t.Logf("%d operations, %d crashes: linearizable", len(c.h.ops), crashes)
}

// crashEvery kills the leader after every n finished operations, and
// restarts it after n more. Every third crash restarts the whole cluster
// instead, so a new leader starts with an empty store. It returns once the
// clients stop, with the number of crashes.
func (c *chaos) crashEvery(ctx context.Context, n int, stopped <-chan struct{}) int {
	crashes, count, victim := 0, 0, ""
	for {
		select {
		case <-stopped:
			if victim != "" {
				c.tc.restart(victim)
			}
			return crashes
		case <-ctx.Done():
			return crashes
		case <-c.opsDone:
		}
		if count++; count%n != 0 {
			continue
		}
		switch {
		case victim != "":
			c.tc.restart(victim)
			victim = ""
		case crashes%3 == 2:
			c.restartEverything()
			crashes++
		default:
			if id, ok := c.tc.findLeader(ctx); ok {
				c.tc.kill(id)
				victim = id
				crashes++
			}
		}
	}
}

func (c *chaos) restartEverything() {
	for _, id := range c.tc.ids {
		c.tc.kill(id)
	}
	for _, id := range c.tc.ids {
		c.tc.restart(id)
	}
}

// runClient does 40 random reads, writes and deletes on two keys, with a
// session like the real client's.
func (c *chaos) runClient(ctx context.Context, client int) {
	rng := rand.New(rand.NewPCG(uint64(client), 1))
	sess := api.Session{ClientID: fmt.Sprintf("chaos-%d", client)}
	for i := range 40 {
		key := []string{"a", "b"}[rng.IntN(2)]
		opCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		switch rng.IntN(5) {
		case 0, 1:
			c.read(opCtx, key)
		case 2:
			sess.Seq++
			sess.FirstPending = sess.Seq
			c.write(opCtx, op{key: key, isWrite: true}, sess)
		default:
			sess.Seq++
			sess.FirstPending = sess.Seq
			c.write(opCtx, op{key: key, isWrite: true, present: true, value: fmt.Sprintf("c%d-%d", client, i)}, sess)
		}
		cancel()
		select {
		case c.opsDone <- struct{}{}:
		default:
		}
	}
}

func (c *chaos) read(ctx context.Context, key string) {
	o := op{key: key, call: c.h.now()}
	var resp *api.GetResponse
	err := c.tc.do(ctx, func(ctx context.Context, s *Server) error {
		var err error
		resp, err = s.Get(ctx, &api.GetRequest{Key: key})
		return err
	})
	o.ret = c.h.now()
	switch {
	case err == nil:
		o.present, o.value = true, string(resp.Value)
	case codeOf(err) == api.CodeNotFound:
	default:
		return // a failed read observed nothing
	}
	c.h.add(o)
}

// write runs a Put (o.present) or a Delete. Without a definite answer it is
// recorded with an unknown outcome: it may or may not have been applied.
func (c *chaos) write(ctx context.Context, o op, sess api.Session) {
	o.call = c.h.now()
	err := c.tc.do(ctx, func(ctx context.Context, s *Server) error {
		if o.present {
			_, err := s.Put(ctx, &api.PutRequest{Key: o.key, Value: []byte(o.value), Session: sess})
			return err
		}
		_, err := s.Delete(ctx, &api.DeleteRequest{Key: o.key, Session: sess})
		return err
	})
	o.ret = c.h.now()
	if err != nil {
		o.ret = math.MaxInt64
	}
	c.h.add(o)
}
