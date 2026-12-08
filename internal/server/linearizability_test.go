package server

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// op is one completed client operation on a single key. Times come from a
// shared logical clock, so call/ret order matches real time.
type op struct {
	key     string
	isWrite bool
	present bool   // write: false means delete; read: false means NOT_FOUND
	value   string // written or read value
	call    int64
	ret     int64 // math.MaxInt64: a write whose outcome is unknown
}

// history records operations from many goroutines.
type history struct {
	clock atomic.Int64
	mu    sync.Mutex
	ops   []op // guarded by mu
}

func (h *history) now() int64 { return h.clock.Add(1) }

func (h *history) add(o op) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ops = append(h.ops, o)
}

// checkLinearizable reports whether every key's history has a sequential
// order that respects real time and register semantics. Keys are checked
// independently: linearizability is a local property (Herlihy & Wing).
func checkLinearizable(ops []op) error {
	byKey := map[string][]op{}
	for _, o := range ops {
		byKey[o.key] = append(byKey[o.key], o)
	}
	for key, keyOps := range byKey {
		c := checker{ops: keyOps, seen: map[string]bool{}}
		if !c.search(make([]bool, len(keyOps)), register{}) {
			return fmt.Errorf("key %q: no linearization of %d operations", key, len(keyOps))
		}
	}
	return nil
}

type register struct {
	present bool
	value   string
}

// checker is a depth-first search in the style of Wing & Gong, with
// memoization of (operations done, register state) pairs already explored.
type checker struct {
	ops  []op
	seen map[string]bool
}

// search tries to extend a linearization in which ops marked done have
// taken effect, leaving the register in state reg.
func (c *checker) search(done []bool, reg register) bool {
	key := memoKey(done, reg)
	if c.seen[key] {
		return false
	}
	c.seen[key] = true

	// An operation can go next only if it was called before every remaining
	// operation returned; otherwise that one must come first.
	minRet, finished := int64(math.MaxInt64), true
	for i, o := range c.ops {
		if !done[i] {
			minRet = min(minRet, o.ret)
			finished = finished && o.ret == math.MaxInt64
		}
	}
	if finished {
		return true // only unknown writes remain; they may never have happened
	}
	for i, o := range c.ops {
		if done[i] || o.call > minRet {
			continue
		}
		next, ok := apply(reg, o)
		if !ok {
			continue
		}
		done[i] = true
		if c.search(done, next) {
			return true
		}
		done[i] = false
	}
	return false
}

// apply runs o on reg; ok is false if o is a read that reg contradicts.
func apply(reg register, o op) (register, bool) {
	if o.isWrite {
		return register{present: o.present, value: o.value}, true
	}
	return reg, o.present == reg.present && (!o.present || o.value == reg.value)
}

func memoKey(done []bool, reg register) string {
	var b strings.Builder
	for _, d := range done {
		if d {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
	}
	fmt.Fprintf(&b, "|%t|%s", reg.present, reg.value)
	return b.String()
}

// sortedByCall returns ops ordered by call time, for readable failures.
func sortedByCall(ops []op) []op {
	out := slices.Clone(ops)
	slices.SortFunc(out, func(a, b op) int { return int(a.call - b.call) })
	return out
}
