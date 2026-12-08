package server

import (
	"math"
	"testing"
)

// The checker itself needs tests: a checker that accepts everything would
// make the chaos test meaningless.
func TestCheckerAcceptsAndRejectsHistories(t *testing.T) {
	const unknown = math.MaxInt64
	w := func(v string, call, ret int64) op {
		return op{key: "x", isWrite: true, present: true, value: v, call: call, ret: ret}
	}
	r := func(v string, call, ret int64) op {
		return op{key: "x", present: v != "", value: v, call: call, ret: ret}
	}
	tests := []struct {
		name string
		ops  []op
		ok   bool
	}{
		{"sequential", []op{w("1", 1, 2), r("1", 3, 4)}, true},
		{"stale read", []op{w("1", 1, 2), w("2", 3, 4), r("1", 5, 6)}, false},
		{"concurrent write either order", []op{w("1", 1, 4), r("1", 2, 3), r("1", 5, 6)}, true},
		{"read before any write", []op{r("", 1, 2), w("1", 3, 4)}, true},
		{"value from nowhere", []op{r("9", 1, 2)}, false},
		{"unknown write may apply", []op{w("1", 1, unknown), r("1", 3, 4)}, true},
		{"unknown write may not apply", []op{w("1", 1, unknown), r("", 3, 4)}, true},
		{"reads disagree on order", []op{w("1", 1, 10), w("2", 2, 10), r("1", 11, 12), r("2", 13, 14), r("1", 15, 16)}, false},
	}
	for _, tt := range tests {
		if err := checkLinearizable(tt.ops); (err == nil) != tt.ok {
			t.Errorf("%s: checkLinearizable = %v, want ok=%v", tt.name, err, tt.ok)
		}
	}
}
