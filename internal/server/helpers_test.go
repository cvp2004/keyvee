package server

import (
	"errors"
	"testing"

	"github.com/cvp2004/keyvee/api"
)

func asAPIError(err error, target **api.Error) bool { return errors.As(err, target) }

// waitForValue blocks until s's local store holds want under key. It checks
// again each time the node applies an entry.
func waitForValue(t *testing.T, s *Server, key, want string) {
	t.Helper()
	ctx := testContext(t)
	for {
		changed := s.node.Changed()
		if v, err := s.store.Get(key); err == nil && string(v) == want {
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("%s never applied %s=%s", s.cfg.ID, key, want)
		}
	}
}

// waitForLeader blocks until s knows leader as the leader.
func waitForLeader(t *testing.T, s *Server, leader string) {
	t.Helper()
	ctx := testContext(t)
	for {
		changed := s.node.Changed()
		if s.node.Status().Leader == leader {
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("%s never learned that %s leads", s.cfg.ID, leader)
		}
	}
}
