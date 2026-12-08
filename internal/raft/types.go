package raft

// Role is a node's role in its current term (§5.1).
type Role uint8

// Roles a node moves between.
const (
	Follower Role = iota
	Candidate
	Leader
)

// String returns the role's name, e.g. "leader".
func (r Role) String() string {
	switch r {
	case Follower:
		return "follower"
	case Candidate:
		return "candidate"
	case Leader:
		return "leader"
	default:
		return "unknown"
	}
}

// MessageType identifies a Raft RPC or its reply.
type MessageType uint8

// Message types. Each RPC in the paper becomes a request message and a
// reply message, sent one way each.
const (
	MsgRequestVote MessageType = iota + 1
	MsgRequestVoteReply
	MsgAppendEntries
	MsgAppendEntriesReply
	// MsgInstallSnapshot (§7) is answered with MsgAppendEntriesReply: the
	// leader only needs to learn the follower's new MatchIndex.
	MsgInstallSnapshot
)

// Entry is one log entry. An entry with empty Data is a no-op.
type Entry struct {
	Index uint64 `json:"index"`
	Term  uint64 `json:"term"`
	Data  []byte `json:"data,omitempty"`
}

// Snapshot is the state machine's state after applying every entry up to
// and including LastIncludedIndex (§7).
type Snapshot struct {
	LastIncludedIndex uint64 `json:"last_included_index"`
	LastIncludedTerm  uint64 `json:"last_included_term"`
	Data              []byte `json:"data"`
}

// Message is a Raft RPC request or reply. Fields that Type doesn't use are
// zero. Names follow Figure 2 of the paper.
type Message struct {
	Type MessageType `json:"type"`
	From string      `json:"from"`
	To   string      `json:"to"`
	Term uint64      `json:"term"`

	// RequestVote (§5.2, §5.4.1).
	LastLogIndex uint64 `json:"last_log_index,omitempty"`
	LastLogTerm  uint64 `json:"last_log_term,omitempty"`
	VoteGranted  bool   `json:"vote_granted,omitempty"`

	// AppendEntries (§5.3).
	PrevLogIndex uint64  `json:"prev_log_index,omitempty"`
	PrevLogTerm  uint64  `json:"prev_log_term,omitempty"`
	Entries      []Entry `json:"entries,omitempty"`
	LeaderCommit uint64  `json:"leader_commit,omitempty"`
	Success      bool    `json:"success,omitempty"`

	// AppendEntries reply hints, not in Figure 2. MatchIndex is the last index
	// the follower now shares with the leader (on success). ConflictIndex is
	// where the leader should retry from (on failure), so it backs up a whole
	// term at a time instead of one entry per round trip (end of §5.3).
	MatchIndex    uint64 `json:"match_index,omitempty"`
	ConflictIndex uint64 `json:"conflict_index,omitempty"`

	// Round is the leader's ReadIndex round, echoed in the reply. A reply
	// carrying round r proves the follower accepted this leader after round r
	// began (see read.go).
	Round uint64 `json:"round,omitempty"`

	// InstallSnapshot (§7).
	Snapshot *Snapshot `json:"snapshot,omitempty"`
}
