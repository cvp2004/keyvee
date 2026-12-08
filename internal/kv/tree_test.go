package kv

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

// checkTree fails t unless tr is a valid B-tree holding exactly want.
func checkTree(t *testing.T, tr *tree, want map[string]string) {
	t.Helper()
	if tr.root != nil {
		if len(tr.root.items) == 0 {
			t.Fatal("root has no items")
		}
		checkNode(t, tr, tr.root)
		depths := map[int]bool{}
		leafDepths(tr.root, 0, depths)
		if len(depths) != 1 {
			t.Fatalf("leaves at depths %v, want one depth", slices.Sorted(maps.Keys(depths)))
		}
	}
	var keys []string
	tr.ascend(func(k string, v []byte) {
		keys = append(keys, k)
		if string(v) != want[k] {
			t.Fatalf("value of %q = %q, want %q", k, v, want[k])
		}
	})
	if wantKeys := slices.Sorted(maps.Keys(want)); !slices.Equal(keys, wantKeys) {
		t.Fatalf("keys in order = %v, want %v", keys, wantKeys)
	}
	if tr.len() != len(want) {
		t.Fatalf("len = %d, want %d", tr.len(), len(want))
	}
}

// checkNode checks n and everything below it. Only non-root nodes have a
// minimum size, so it checks that for n's children.
func checkNode(t *testing.T, tr *tree, n *node) {
	t.Helper()
	if len(n.items) > tr.maxItems() {
		t.Fatalf("node has %d items; max is %d", len(n.items), tr.maxItems())
	}
	if !n.leaf() && len(n.children) != len(n.items)+1 {
		t.Fatalf("node has %d items and %d children", len(n.items), len(n.children))
	}
	for _, c := range n.children {
		if len(c.items) < tr.minItems() {
			t.Fatalf("node has %d items; min is %d", len(c.items), tr.minItems())
		}
		checkNode(t, tr, c)
	}
}

func leafDepths(n *node, depth int, out map[int]bool) {
	if n.leaf() {
		out[depth] = true
		return
	}
	for _, c := range n.children {
		leafDepths(c, depth+1, out)
	}
}

// randomOp applies one random set or delete to both tr and the model.
func randomOp(rng *rand.Rand, tr *tree, model map[string]string, step int) {
	key := fmt.Sprintf("k%03d", rng.IntN(300))
	if rng.IntN(3) == 0 {
		tr.delete(key)
		delete(model, key)
		return
	}
	value := fmt.Sprintf("v%d", step)
	tr.set(key, []byte(value))
	model[key] = value
}

func TestTreeMatchesAMapUnderRandomOps(t *testing.T) {
	for _, degree := range []int{2, 3, storeDegree} {
		t.Run(fmt.Sprintf("degree%d", degree), func(t *testing.T) {
			rng := rand.New(rand.NewPCG(uint64(degree), 7))
			tr, model := newTree(degree), map[string]string{}
			for step := range 3000 {
				randomOp(rng, tr, model, step)
				if degree < storeDegree || step%100 == 0 {
					checkTree(t, tr, model)
				}
			}
			for key := range model { // empty it completely
				tr.delete(key)
				delete(model, key)
			}
			checkTree(t, tr, model)
			if tr.root != nil {
				t.Fatal("empty tree still has a root")
			}
		})
	}
}

func TestTreeGet(t *testing.T) {
	tr := newTree(2)
	for i := range 50 {
		tr.set(fmt.Sprint(i), []byte{byte(i)})
	}
	if v, ok := tr.get("42"); !ok || v[0] != 42 {
		t.Fatalf(`get("42") = %v, %v`, v, ok)
	}
	if _, ok := tr.get("missing"); ok {
		t.Fatal(`get("missing") found something`)
	}
}

// Changing either tree after clone must never show through to the other.
func TestCloneIsIsolatedFromBothSides(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	orig, origModel := newTree(2), map[string]string{}
	for step := range 500 {
		randomOp(rng, orig, origModel, step)
	}
	clone, cloneModel := orig.clone(), maps.Clone(origModel)
	frozen := maps.Clone(origModel)
	third := clone.clone() // a clone of a clone, left untouched

	for step := range 2000 {
		randomOp(rng, orig, origModel, step)
		randomOp(rng, clone, cloneModel, -step)
	}
	checkTree(t, orig, origModel)
	checkTree(t, clone, cloneModel)
	checkTree(t, third, frozen)
}
