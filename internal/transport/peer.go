package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/cvp2004/keyvee/internal/raft"
)

// PeerPath is where a node accepts Raft messages from its peers: a POST
// whose body is a JSON array of raft.Message. InstallSnapshot goes to
// SnapshotPath instead.
const PeerPath = "/raft/v1/Messages"

// Sending limits. When a peer's queue is full, Send drops new messages;
// Raft treats that like a lost packet and retries.
const (
	peerQueueLen = 1024            // messages waiting per peer
	maxBatch     = 128             // messages per request
	peerTimeout  = 2 * time.Second // per request
)

// Stepper receives Raft messages. *raft.Node implements it.
type Stepper interface {
	Step(m raft.Message)
}

// Peers sends Raft messages to other nodes over HTTP. Each peer has its own
// queue and sender goroutine, so a slow or dead peer can't delay the others.
type Peers struct {
	addrs  map[string]string            // node ID → host:port
	queues map[string]chan raft.Message // node ID → outgoing queue
	http   *http.Client
}

// NewPeers returns a Peers for the given node ID → host:port map, which must
// not include this node. Call Run to start sending.
func NewPeers(addrs map[string]string) *Peers {
	p := &Peers{
		addrs:  addrs,
		queues: map[string]chan raft.Message{},
		http:   &http.Client{Timeout: peerTimeout},
	}
	for id := range addrs {
		p.queues[id] = make(chan raft.Message, peerQueueLen)
	}
	return p
}

// Send queues m for m.To without blocking. It drops m if the peer is unknown
// or its queue is full. It implements raft.Sender.
func (p *Peers) Send(m raft.Message) {
	select {
	case p.queues[m.To] <- m:
	default:
	}
}

// Run sends queued messages until ctx is cancelled.
func (p *Peers) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for id, q := range p.queues {
		wg.Go(func() { p.sendLoop(ctx, p.addrs[id], q) })
	}
	wg.Wait()
}

// sendLoop posts batches from q to addr, in order, until ctx ends.
func (p *Peers) sendLoop(ctx context.Context, addr string, q <-chan raft.Message) {
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-q:
			// A failed send is a lost batch; Raft resends what matters.
			_ = p.post(ctx, addr, drain(q, []raft.Message{m}))
		}
	}
}

// drain appends whatever is already queued, up to maxBatch messages.
func drain(q <-chan raft.Message, batch []raft.Message) []raft.Message {
	for len(batch) < maxBatch {
		select {
		case m := <-q:
			batch = append(batch, m)
		default:
			return batch
		}
	}
	return batch
}

// post sends batch to addr in order: each InstallSnapshot on its own to
// SnapshotPath, and each run of other messages as one JSON array to
// PeerPath. It stops at the first failure, dropping the rest.
func (p *Peers) post(ctx context.Context, addr string, batch []raft.Message) error {
	for len(batch) > 0 {
		n := 1
		var req *http.Request
		var err error
		if isInstallSnapshot(batch[0]) {
			req, err = snapshotRequest(ctx, addr, batch[0])
		} else {
			if n = slices.IndexFunc(batch, isInstallSnapshot); n < 0 {
				n = len(batch)
			}
			req, err = messagesRequest(ctx, addr, batch[:n])
		}
		if err == nil {
			err = p.do(req)
		}
		if err != nil {
			return err
		}
		batch = batch[n:]
	}
	return nil
}

// messagesRequest builds the POST of msgs, as a JSON array, to PeerPath.
func messagesRequest(ctx context.Context, addr string, msgs []raft.Message) (*http.Request, error) {
	body, err := json.Marshal(msgs)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+PeerPath, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// snapshotRequest builds the POST of m to SnapshotPath: the binary header,
// then the snapshot's data, streamed from m without copying it.
func snapshotRequest(ctx context.Context, addr string, m raft.Message) (*http.Request, error) {
	header := installSnapshotHeader(m)
	body := io.MultiReader(bytes.NewReader(header), bytes.NewReader(m.Snapshot.Data))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+SnapshotPath, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(len(header) + len(m.Snapshot.Data))
	req.Header.Set("Content-Type", "application/octet-stream")
	return req, nil
}

// do sends req and discards the reply: peers answer 204, or an error status
// that Raft's retries cover anyway.
func (p *Peers) do(req *http.Request) error {
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// peerHandler accepts message batches from peers and steps them into node.
func peerHandler(node Stepper) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var batch []raft.Message
		if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, m := range batch {
			node.Step(m)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
