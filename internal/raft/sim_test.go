package raft

import (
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
	rng   *rand.Rand
	now   int

	inFlight []delivery
	group    map[string]int  // partition group per node; only equal groups can talk
	down     map[string]bool // crashed nodes neither tick nor receive

	dropRate float64 // probability that a message is lost
	maxDelay int     // messages arrive 1..maxDelay+1 ticks after being sent

	leaderOf map[uint64]string // term → leader, to check election safety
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
		t:        t,
		nodes:    map[string]*core{},
		rng:      rand.New(rand.NewPCG(seed, 0)),
		group:    map[string]int{},
		down:     map[string]bool{},
		leaderOf: map[uint64]string{},
	}
	for i := 1; i <= n; i++ {
		s.ids = append(s.ids, fmt.Sprintf("n%d", i))
	}
	for _, id := range s.ids {
		s.nodes[id] = s.newNode(id)
	}
	return s
}

func (s *sim) newNode(id string) *core {
	return newCore(coreConfig{
		id:             id,
		peers:          slices.DeleteFunc(slices.Clone(s.ids), func(p string) bool { return p == id }),
		electionTicks:  testElectionTicks,
		heartbeatTicks: testHeartbeatTicks,
		rand:           rand.New(rand.NewPCG(s.rng.Uint64(), 0)),
		logger:         slog.New(slog.DiscardHandler),
	})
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
				s.collect(id)
			}
		}
		s.deliverDue()
		s.checkSafety()
	}
}

// collect moves a node's outbox onto the network.
func (s *sim) collect(id string) {
	for _, m := range s.nodes[id].takeMsgs() {
		if s.rng.Float64() < s.dropRate {
			continue
		}
		delay := 1
		if s.maxDelay > 0 {
			delay += s.rng.IntN(s.maxDelay + 1)
		}
		s.inFlight = append(s.inFlight, delivery{at: s.now + delay, msg: m})
	}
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
		s.collect(m.To)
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
