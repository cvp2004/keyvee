package transport

import (
	"context"
	"net/http/httptest"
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

func TestSendToUnknownPeerIsDropped(t *testing.T) {
	NewPeers(map[string]string{}).Send(raft.Message{To: "nobody"}) // must not block or panic
}
