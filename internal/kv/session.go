package kv

import "maps"

// sessions makes retried writes idempotent (Raft dissertation §6.3). For
// each client it keeps the Seqs it applied, minus those below the client's
// FirstPending: the client has a response for those and won't retry them.
// Tracking a set, not just the highest Seq, keeps concurrent requests from
// one client correct when they commit out of order.
type sessions map[string]*session

type session struct {
	FirstPending uint64              `json:"first_pending"`
	Applied      map[uint64]struct{} `json:"applied,omitempty"`
}

// admit reports whether the command (clientID, seq) should be applied, and
// records it. A command with no clientID is always applied.
func (ss sessions) admit(clientID string, seq, firstPending uint64) bool {
	if clientID == "" {
		return true
	}
	s, ok := ss[clientID]
	if !ok {
		s = &session{Applied: map[uint64]struct{}{}}
		ss[clientID] = s
	}
	defer s.forgetBelow(firstPending)
	if _, done := s.Applied[seq]; done || seq < s.FirstPending {
		return false
	}
	s.Applied[seq] = struct{}{}
	return true
}

func (s *session) forgetBelow(firstPending uint64) {
	if firstPending <= s.FirstPending {
		return
	}
	s.FirstPending = firstPending
	maps.DeleteFunc(s.Applied, func(seq uint64, _ struct{}) bool { return seq < firstPending })
}

// clone returns a deep copy, for a snapshot to encode while ss keeps
// changing. It costs one copy per client and per retained Seq, which stays
// small because each client's set is trimmed below its FirstPending.
func (ss sessions) clone() sessions {
	out := make(sessions, len(ss))
	for id, s := range ss {
		out[id] = &session{FirstPending: s.FirstPending, Applied: maps.Clone(s.Applied)}
	}
	return out
}
