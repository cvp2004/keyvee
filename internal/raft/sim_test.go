package raft

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"testing"
)

// sim is a deterministic simulated cluster. Every node is a core; the network
// is a queue of messages that sim delivers, delays, drops or blocks. The same
// seed always produces the same run, so a failure can be replayed exactly.
type sim struct {
	t     *testing.T
	ids   []string
	nodes map[string]*core
	disks map[string]*memStorage // survive crashes
	rng   *rand.Rand
	now   int

	inFlight []delivery
	group    map[string]int  // partition group per node; only equal groups can talk
	down     map[string]bool // crashed nodes neither tick nor receive

	dropRate      float64            // probability that a message is lost
	dupRate       float64            // probability that a message is delivered twice
	blocked       map[[2]string]bool // one-way cuts: {from, to} messages are lost
	snapshotEvery uint64             // compact a node's log every this many applied entries; 0 = never
	maxDelay      int                // messages arrive 1..maxDelay+1 ticks after being sent

	leaderOf  map[uint64]string  // term → leader, to check election safety
	applied   map[string][]Entry // per node: entries applied, in order
	appliedAt map[uint64]Entry   // index → the entry first applied there, by any node
}

type delivery struct {
	at  int
	msg Message
}

const (
	testElectionTicks  = 10
	testHeartbeatTicks = 2
)

func newSim(t *testing.T, n int, seed uint64) *sim {
	t.Helper()
	s := &sim{
		t:         t,
		nodes:     map[string]*core{},
		disks:     map[string]*memStorage{},
		rng:       rand.New(rand.NewPCG(seed, 0)),
		group:     map[string]int{},
		down:      map[string]bool{},
		blocked:   map[[2]string]bool{},
		leaderOf:  map[uint64]string{},
		applied:   map[string][]Entry{},
		appliedAt: map[uint64]Entry{},
	}
	for i := 1; i <= n; i++ {
		s.ids = append(s.ids, fmt.Sprintf("n%d", i))
	}
	for _, id := range s.ids {
		s.disks[id] = &memStorage{}
		s.nodes[id] = s.newNode(id)
	}
	return s
}

func (s *sim) newNode(id string) *core {
	c := newCore(coreConfig{
		id:             id,
		peers:          slices.DeleteFunc(slices.Clone(s.ids), func(p string) bool { return p == id }),
		electionTicks:  testElectionTicks,
		heartbeatTicks: testHeartbeatTicks,
		rand:           rand.New(rand.NewPCG(s.rng.Uint64(), 0)),
		logger:         slog.New(slog.DiscardHandler),
	})
	snap, err := c.load(s.disks[id])
	if err != nil {
		s.t.Fatalf("load %s: %v", id, err)
	}
	if snap != nil {
		s.installSnapshot(id, snap)
	}
	return c
}

// crash stops node id, losing everything it hasn't saved.
func (s *sim) crash(id string) { s.down[id] = true }

// restart rebuilds node id from its saved state, with a fresh state machine.
func (s *sim) restart(id string) {
	s.applied[id] = nil
	s.nodes[id] = s.newNode(id)
	s.down[id] = false
}

// run advances the cluster by ticks steps. Each step ticks every live node,
// then delivers every message that is due.
func (s *sim) run(ticks int) {
	s.t.Helper()
	for range ticks {
		s.now++
		for _, id := range s.ids {
			if !s.down[id] {
				s.nodes[id].tick()
				s.afterStep(id)
			}
		}
		s.deliverDue()
		s.checkSafety()
	}
}

// collect moves a node's outbox onto the network.
func (s *sim) collect(id string) {
	for _, m := range s.nodes[id].takeMsgs() {
		if s.rng.Float64() < s.dropRate || s.blocked[[2]string{m.From, m.To}] {
			continue
		}
		s.enqueue(m)
		if s.rng.Float64() < s.dupRate {
			s.enqueue(m)
		}
	}
}

// enqueue puts m on the network with a random delay; delays reorder messages.
func (s *sim) enqueue(m Message) {
	delay := 1
	if s.maxDelay > 0 {
		delay += s.rng.IntN(s.maxDelay + 1)
	}
	s.inFlight = append(s.inFlight, delivery{at: s.now + delay, msg: m})
}

func (s *sim) deliverDue() {
	var due, later []delivery
	for _, d := range s.inFlight {
		if d.at <= s.now {
			due = append(due, d)
		} else {
			later = append(later, d)
		}
	}
	s.inFlight = later
	for _, d := range due {
		m := d.msg
		if s.down[m.To] || s.group[m.From] != s.group[m.To] {
			continue
		}
		s.nodes[m.To].step(m)
		s.afterStep(m.To)
	}
}

// checkSafety fails the test if two nodes ever lead the same term (§5.2).
func (s *sim) checkSafety() {
	s.t.Helper()
	for _, id := range s.ids {
		c := s.nodes[id]
		if c.role != Leader {
			continue
		}
		if prev, ok := s.leaderOf[c.currentTerm]; ok && prev != id {
			s.t.Fatalf("tick %d: two leaders in term %d: %s and %s", s.now, c.currentTerm, prev, id)
		}
		s.leaderOf[c.currentTerm] = id
	}
}

// partition splits the cluster; nodes in different groups can't talk.
// Nodes not listed join group 0.
func (s *sim) partition(groups ...[]string) {
	clear(s.group)
	for i, g := range groups {
		for _, id := range g {
			s.group[id] = i + 1
		}
	}
}

func (s *sim) heal() { clear(s.group) }

// leaders returns the IDs of live nodes that currently believe they lead.
func (s *sim) leaders() []string {
	var ids []string
	for _, id := range s.ids {
		if !s.down[id] && s.nodes[id].role == Leader {
			ids = append(ids, id)
		}
	}
	return ids
}

// leaderAmong returns the single leader among ids, failing if there isn't one.
func (s *sim) leaderAmong(ids ...string) string {
	s.t.Helper()
	var found []string
	for _, id := range ids {
		if s.nodes[id].role == Leader {
			found = append(found, id)
		}
	}
	if len(found) != 1 {
		s.t.Fatalf("tick %d: want exactly one leader among %v, got %v", s.now, ids, found)
	}
	return found[0]
}

func (s *sim) others(id string) []string {
	return slices.DeleteFunc(slices.Clone(s.ids), func(p string) bool { return p == id })
}

// afterStep saves a node's changes, then collects its outgoing messages and
// applies what it committed: the same order Node uses.
func (s *sim) afterStep(id string) {
	c := s.nodes[id]
	if err := c.save(s.disks[id]); err != nil {
		s.t.Fatal(err)
	}
	s.collect(id)
	snap, entries := c.takeCommitted()
	if snap != nil {
		s.installSnapshot(id, snap)
	}
	for _, e := range entries {
		s.apply(id, e)
	}
	s.maybeCompact(id)
}

// maybeCompact snapshots node id like Node does: its state machine state is
// the list of entries it applied, encoded as JSON.
func (s *sim) maybeCompact(id string) {
	c := s.nodes[id]
	if s.snapshotEvery == 0 || c.lastApplied-c.log.entries[0].Index < s.snapshotEvery {
		return
	}
	data, err := json.Marshal(s.applied[id])
	if err != nil {
		s.t.Fatal(err)
	}
	c.compact(c.lastApplied, data)
	if err := c.save(s.disks[id]); err != nil {
		s.t.Fatal(err)
	}
}

// installSnapshot replaces node id's state machine with snap, checking it
// against what other nodes applied.
func (s *sim) installSnapshot(id string, snap *Snapshot) {
	s.t.Helper()
	var entries []Entry
	if err := json.Unmarshal(snap.Data, &entries); err != nil {
		s.t.Fatalf("%s: bad snapshot: %v", id, err)
	}
	s.applied[id] = nil
	for _, e := range entries {
		s.apply(id, e)
	}
}

// apply records that id applied e, failing the test if any node applied a
// different entry at the same index (State Machine Safety, §5.4.3) or if
// entries are applied out of order.
func (s *sim) apply(id string, e Entry) {
	s.t.Helper()
	if n := len(s.applied[id]); n > 0 && s.applied[id][n-1].Index+1 != e.Index {
		s.t.Fatalf("tick %d: %s applied index %d after %d", s.now, id, e.Index, s.applied[id][n-1].Index)
	}
	if prev, ok := s.appliedAt[e.Index]; ok && (prev.Term != e.Term || string(prev.Data) != string(e.Data)) {
		s.t.Fatalf("tick %d: %s applied %+v at index %d, but another node applied %+v", s.now, id, e, e.Index, prev)
	}
	s.appliedAt[e.Index] = e
	s.applied[id] = append(s.applied[id], e)
}

// propose submits data to some node that believes it leads. It returns
// false if there is none.
func (s *sim) propose(data string) bool {
	for _, id := range s.leaders() {
		if s.proposeTo(id, data) {
			return true
		}
	}
	return false
}

// proposeTo submits data to node id, reporting whether it accepted it.
func (s *sim) proposeTo(id, data string) bool {
	_, _, err := s.nodes[id].propose([]byte(data))
	s.afterStep(id)
	return err == nil
}

// appliedData returns the non-no-op payloads id has applied, in order.
func (s *sim) appliedData(id string) []string {
	var out []string
	for _, e := range s.applied[id] {
		if len(e.Data) > 0 {
			out = append(out, string(e.Data))
		}
	}
	return out
}
