package kv

import (
	"slices"
	"strings"
)

// storeDegree is the B-tree degree Store uses: nodes hold 31–63 items, so a
// million keys fit in a tree four levels deep. The etcd index uses 32 too.
const storeDegree = 32

// tree is an ordered map from string keys to values: a B-tree whose clone
// is O(1) and copy-on-write. A clone shares every node with the original;
// either tree copies a shared node the first time it changes it, so neither
// sees the other's changes. Nodes are never changed in place once shared,
// so a clone can be read while the original keeps changing.
//
// A tree is not safe for concurrent use; Store guards it with its mutex.
type tree struct {
	degree int // nodes hold degree-1 to 2*degree-1 items (the root may hold fewer)
	root   *node
	length int
	owner  *owner // nodes with this owner are this tree's alone, so may change in place
}

// owner identifies which tree may change a node in place. It has a field
// so that each new owner has a distinct address.
type owner struct{ _ byte }

type item struct {
	key   string
	value []byte
}

// node is a B-tree node. Internal nodes have len(items)+1 children.
type node struct {
	items    []item
	children []*node
	owner    *owner
}

func newTree(degree int) *tree {
	return &tree{degree: degree, owner: &owner{}}
}

func (t *tree) maxItems() int { return 2*t.degree - 1 }
func (t *tree) minItems() int { return t.degree - 1 }

// clone returns a copy of t in O(1). Both trees get new owners, so every
// existing node becomes shared and is copied before either tree changes it.
func (t *tree) clone() *tree {
	c := *t
	t.owner, c.owner = &owner{}, &owner{}
	return &c
}

func (t *tree) len() int { return t.length }

// get returns the value under key.
func (t *tree) get(key string) ([]byte, bool) {
	for n := t.root; n != nil; {
		i, found := n.find(key)
		if found {
			return n.items[i].value, true
		}
		if n.leaf() {
			break
		}
		n = n.children[i]
	}
	return nil, false
}

// ascend calls fn for every item in key order.
func (t *tree) ascend(fn func(key string, value []byte)) {
	if t.root != nil {
		t.root.ascend(fn)
	}
}

// set stores value under key, replacing any existing value.
func (t *tree) set(key string, value []byte) {
	if t.root == nil {
		t.root = &node{items: []item{{key, value}}, owner: t.owner}
		t.length++
		return
	}
	t.root = t.mutable(t.root)
	if len(t.root.items) >= t.maxItems() {
		// Split a full root first, so insert never has to split upwards.
		left := t.root
		mid, right := t.split(left)
		t.root = &node{items: []item{mid}, children: []*node{left, right}, owner: t.owner}
	}
	if t.insert(t.root, item{key, value}) {
		t.length++
	}
}

// delete removes key. Deleting a missing key does nothing.
func (t *tree) delete(key string) {
	if t.root == nil {
		return
	}
	t.root = t.mutable(t.root)
	if _, ok := t.remove(t.root, key, removeKey); ok {
		t.length--
	}
	if len(t.root.items) == 0 { // the root shrank: drop a level
		if t.root.leaf() {
			t.root = nil
		} else {
			t.root = t.root.children[0]
		}
	}
}

// mutable returns n if t owns it, or a copy of n that t owns.
func (t *tree) mutable(n *node) *node {
	if n.owner == t.owner {
		return n
	}
	return &node{items: slices.Clone(n.items), children: slices.Clone(n.children), owner: t.owner}
}

// insert adds it below n, which t owns and which isn't full. It reports
// whether the key is new.
func (t *tree) insert(n *node, it item) bool {
	i, found := n.find(it.key)
	if found {
		n.items[i].value = it.value
		return false
	}
	if n.leaf() {
		n.items = slices.Insert(n.items, i, it)
		return true
	}
	if len(n.children[i].items) >= t.maxItems() {
		// Split the full child first; its middle item moves up into n.
		child := t.mutable(n.children[i])
		mid, right := t.split(child)
		n.items = slices.Insert(n.items, i, mid)
		n.children[i] = child
		n.children = slices.Insert(n.children, i+1, right)
		switch c := strings.Compare(it.key, mid.key); {
		case c == 0:
			n.items[i].value = it.value
			return false
		case c > 0:
			i++
		}
	}
	n.children[i] = t.mutable(n.children[i])
	return t.insert(n.children[i], it)
}

// split splits n, which t owns, around its middle item. The node keeps the lower
// half; it returns the middle item and a new node with the upper half.
func (t *tree) split(n *node) (item, *node) {
	i := len(n.items) / 2
	mid := n.items[i]
	right := &node{items: slices.Clone(n.items[i+1:]), owner: t.owner}
	clear(n.items[i:]) // drop references, for the garbage collector
	n.items = n.items[:i]
	if !n.leaf() {
		right.children = slices.Clone(n.children[i+1:])
		clear(n.children[i+1:])
		n.children = n.children[:i+1]
	}
	return mid, right
}

// removeKind says what remove removes.
type removeKind int

const (
	removeKey removeKind = iota // the item with the given key
	removeMax                   // the largest item
)

// remove removes an item from below n, which t owns, and returns it. Before
// descending into a child, it makes sure the child has more than the
// minimum number of items, so removing one never leaves it too small.
func (t *tree) remove(n *node, key string, kind removeKind) (item, bool) {
	i, found := len(n.items), false
	if kind == removeKey {
		i, found = n.find(key)
	}
	if n.leaf() {
		if kind == removeMax {
			i, found = len(n.items)-1, true
		}
		if !found {
			return item{}, false
		}
		out := n.items[i]
		n.items = slices.Delete(n.items, i, i+1)
		return out, true
	}
	if len(n.children[i].items) <= t.minItems() {
		t.grow(n, i)
		return t.remove(n, key, kind) // the tree around i changed; look again
	}
	child := t.mutable(n.children[i])
	n.children[i] = child
	if found {
		// Replace the item with its predecessor, the largest item below it.
		out := n.items[i]
		n.items[i], _ = t.remove(child, "", removeMax)
		return out, true
	}
	return t.remove(child, key, kind)
}

// grow gives n's child i, which has the minimum number of items, one more:
// it borrows one through n from a sibling that can spare one, or else
// merges the child with a sibling.
func (t *tree) grow(n *node, i int) {
	switch {
	case i > 0 && len(n.children[i-1].items) > t.minItems():
		t.borrowFromLeft(n, i)
	case i < len(n.items) && len(n.children[i+1].items) > t.minItems():
		t.borrowFromRight(n, i)
	case i == len(n.items):
		t.merge(n, i-1)
	default:
		t.merge(n, i)
	}
}

func (t *tree) borrowFromLeft(n *node, i int) {
	child, left := t.mutable(n.children[i]), t.mutable(n.children[i-1])
	last := len(left.items) - 1
	child.items = slices.Insert(child.items, 0, n.items[i-1])
	n.items[i-1] = left.items[last]
	left.items = slices.Delete(left.items, last, last+1)
	if !left.leaf() {
		lastChild := len(left.children) - 1
		child.children = slices.Insert(child.children, 0, left.children[lastChild])
		left.children = slices.Delete(left.children, lastChild, lastChild+1)
	}
	n.children[i-1], n.children[i] = left, child
}

func (t *tree) borrowFromRight(n *node, i int) {
	child, right := t.mutable(n.children[i]), t.mutable(n.children[i+1])
	child.items = append(child.items, n.items[i])
	n.items[i] = right.items[0]
	right.items = slices.Delete(right.items, 0, 1)
	if !right.leaf() {
		child.children = append(child.children, right.children[0])
		right.children = slices.Delete(right.children, 0, 1)
	}
	n.children[i], n.children[i+1] = child, right
}

// merge joins n's children i and i+1, with n's item i between them, into
// one child.
func (t *tree) merge(n *node, i int) {
	child, right := t.mutable(n.children[i]), n.children[i+1]
	child.items = append(child.items, n.items[i])
	child.items = append(child.items, right.items...)
	child.children = append(child.children, right.children...)
	n.items = slices.Delete(n.items, i, i+1)
	n.children = slices.Delete(n.children, i+1, i+2)
	n.children[i] = child
}

func (n *node) leaf() bool { return len(n.children) == 0 }

// find returns where key is in n.items, or where it would be inserted.
func (n *node) find(key string) (int, bool) {
	return slices.BinarySearchFunc(n.items, key, func(it item, key string) int {
		return strings.Compare(it.key, key)
	})
}

func (n *node) ascend(fn func(key string, value []byte)) {
	for i, it := range n.items {
		if !n.leaf() {
			n.children[i].ascend(fn)
		}
		fn(it.key, it.value)
	}
	if !n.leaf() {
		n.children[len(n.children)-1].ascend(fn)
	}
}
