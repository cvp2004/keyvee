package raft

// raftLog is the in-memory log. Its first element is a sentinel holding the
// index and term just before the first real entry (0 and 0 for an empty
// log), so lookups never special-case "no previous entry".
type raftLog struct {
	entries []Entry
}

func newLog() *raftLog {
	return &raftLog{entries: []Entry{{}}}
}

func (l *raftLog) lastIndex() uint64 { return l.entries[len(l.entries)-1].Index }
func (l *raftLog) lastTerm() uint64  { return l.entries[len(l.entries)-1].Term }

// isUpToDate reports whether a log ending at (lastIndex, lastTerm) is at least
// as up-to-date as this one (§5.4.1).
func (l *raftLog) isUpToDate(lastIndex, lastTerm uint64) bool {
	if lastTerm != l.lastTerm() {
		return lastTerm > l.lastTerm()
	}
	return lastIndex >= l.lastIndex()
}
