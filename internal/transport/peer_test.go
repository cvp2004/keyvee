package transport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cvp2004/keyvee/internal/raft"
)

// inbox is a Stepper that forwards messages to a channel.
type inbox chan raft.Message

func (in inbox) Step(m raft.Message) { in <- m }

func TestPeersDeliverMessagesInOrder(t *testing.T) {
	in := make(inbox, 100)
	srv := httptest.NewServer(NewHandler(&fakeKV{}, in, nil))
	defer srv.Close()

	peers := NewPeers(map[string]string{"n2": strings.TrimPrefix(srv.URL, "http://")})
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() { peers.Run(ctx) })
	defer func() { cancel(); wg.Wait() }()

	for i := range uint64(50) {
		peers.Send(raft.Message{Type: raft.MsgAppendEntries, From: "n1", To: "n2", Term: i})
	}
	for want := range uint64(50) {
		if m := <-in; m.Term != want || m.Entries != nil {
			t.Fatalf("got message with term %d, want %d", m.Term, want)
		}
	}
}

// InstallSnapshot travels as raw bytes on its own route, and the messages
// around it still arrive in order.
func TestPeersSendSnapshotsAsRawBytesInOrder(t *testing.T) {
	in := make(inbox, 100)
	var mu sync.Mutex
	var paths []string
	h := NewHandler(&fakeKV{}, in, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path+" "+r.Header.Get("Content-Type"))
		mu.Unlock()
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()

	peers := NewPeers(map[string]string{"n2": strings.TrimPrefix(srv.URL, "http://")})
	data := []byte{0, 1, 2, 0xff, '{'}
	snap := raft.Message{
		Type: raft.MsgInstallSnapshot, From: "n1", To: "n2", Term: 7, Round: 3,
		Snapshot: &raft.Snapshot{LastIncludedIndex: 40, LastIncludedTerm: 6, Data: data},
	}
	// Queue all three before Run, so they are drained as one batch.
	peers.Send(raft.Message{Type: raft.MsgAppendEntries, From: "n1", To: "n2", Term: 7})
	peers.Send(snap)
	peers.Send(raft.Message{Type: raft.MsgAppendEntries, From: "n1", To: "n2", Term: 8})

	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() { peers.Run(ctx) })
	defer func() { cancel(); wg.Wait() }()

	if m := <-in; m.Type != raft.MsgAppendEntries || m.Term != 7 {
		t.Fatalf("first message = %+v, want AppendEntries term 7", m)
	}
	if m := <-in; !reflect.DeepEqual(m, snap) {
		t.Fatalf("snapshot message = %+v, want %+v", m, snap)
	}
	if m := <-in; m.Type != raft.MsgAppendEntries || m.Term != 8 {
		t.Fatalf("third message = %+v, want AppendEntries term 8", m)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{PeerPath + " application/json", SnapshotPath + " application/octet-stream", PeerPath + " application/json"}
	if !slices.Equal(paths, want) {
		t.Fatalf("requests = %q, want %q", paths, want)
	}
}

func TestDecodeInstallSnapshotRejectsShortHeaders(t *testing.T) {
	header := installSnapshotHeader(raft.Message{From: "n1", To: "n2", Snapshot: &raft.Snapshot{}})
	for i := range header {
		if _, err := decodeInstallSnapshot(header[:i]); err == nil {
			t.Fatalf("decode(first %d of %d header bytes) succeeded, want error", i, len(header))
		}
	}
	m, err := decodeInstallSnapshot(header)
	if err != nil || m.From != "n1" || m.To != "n2" || len(m.Snapshot.Data) != 0 {
		t.Fatalf("decode(header, no data) = %+v, %v", m, err)
	}
}

func TestSendToUnknownPeerIsDropped(t *testing.T) {
	NewPeers(map[string]string{}).Send(raft.Message{To: "nobody"}) // must not block or panic
}
