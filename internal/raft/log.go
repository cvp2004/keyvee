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

func (l *raftLog) firstIndex() uint64 { return l.entries[0].Index + 1 }
func (l *raftLog) lastIndex() uint64  { return l.entries[len(l.entries)-1].Index }
func (l *raftLog) lastTerm() uint64   { return l.entries[len(l.entries)-1].Term }

// term returns the term of the entry at index i; the sentinel's index counts.
// The second result is false if i is outside the log.
func (l *raftLog) term(i uint64) (uint64, bool) {
	first := l.entries[0].Index
	if i < first || i > l.lastIndex() {
		return 0, false
	}
	return l.entries[i-first].Term, true
}

// slice returns a copy of up to maxEntries entries starting at index lo.
func (l *raftLog) slice(lo uint64, maxEntries int) []Entry {
	if lo < l.firstIndex() || lo > l.lastIndex() {
		return nil
	}
	start := int(lo - l.entries[0].Index)
	end := min(start+maxEntries, len(l.entries))
	return append([]Entry(nil), l.entries[start:end]...)
}

func (l *raftLog) append(entries ...Entry) {
	l.entries = append(l.entries, entries...)
}

// truncateAfter deletes every entry with an index greater than i.
func (l *raftLog) truncateAfter(i uint64) {
	if i < l.lastIndex() {
		l.entries = l.entries[:i-l.entries[0].Index+1]
	}
}

// firstIndexOfTerm returns the first index, at or before i, of the run of
// entries that share the term of the entry at i.
func (l *raftLog) firstIndexOfTerm(i uint64) uint64 {
	t, _ := l.term(i)
	for i > l.firstIndex() {
		if prev, _ := l.term(i - 1); prev != t {
			break
		}
		i--
	}
	return i
}

// compact discards entries up to and including index, which must be in the
// log. The sentinel then records index and its term.
func (l *raftLog) compact(index uint64) {
	t, _ := l.term(index)
	rest := l.entries[index-l.entries[0].Index+1:]
	l.entries = append([]Entry{{Index: index, Term: t}}, rest...)
}

// reset discards every entry and starts the log after (index, term).
func (l *raftLog) reset(index, term uint64) {
	l.entries = []Entry{{Index: index, Term: term}}
}

// isUpToDate reports whether a log ending at (lastIndex, lastTerm) is at least
// as up-to-date as this one (§5.4.1).
func (l *raftLog) isUpToDate(lastIndex, lastTerm uint64) bool {
	if lastTerm != l.lastTerm() {
		return lastTerm > l.lastTerm()
	}
	return lastIndex >= l.lastIndex()
}
