package server

import (
	"context"
	"errors"

	"github.com/cvp2004/keyvee/api"
	"github.com/cvp2004/keyvee/internal/kv"
	"github.com/cvp2004/keyvee/internal/raft"
	"github.com/cvp2004/keyvee/internal/transport"
)

// Compile-time check that *Server implements api.KV.
var _ api.KV = (*Server)(nil)

// Get implements api.KV. It is linearizable on every node: it answers from
// this node's store only after applying every write committed before the
// read arrived, as confirmed by the leader (see readBarrier).
func (s *Server) Get(ctx context.Context, req *api.GetRequest) (*api.GetResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
		return nil, err
	}
	if err := s.readBarrier(ctx); err != nil {
		return nil, err
	}
	v, err := s.store.Get(req.Key)
	if errors.Is(err, kv.ErrNotFound) {
		return nil, api.Errorf(api.CodeNotFound, "key %q not found", req.Key)
	}
	if err != nil {
		return nil, err
	}
	return &api.GetResponse{Value: v}, nil
}

// Put implements api.KV. A follower forwards it to the leader.
func (s *Server) Put(ctx context.Context, req *api.PutRequest) (*api.PutResponse, error) {
	resp, err := s.leaderPut(ctx, req)
	return viaLeader(resp, err, func(addr string) (*api.PutResponse, error) {
		return s.fwd.Put(ctx, addr, req)
	})
}

// leaderPut runs a Put on this node, if it is the leader.
func (s *Server) leaderPut(ctx context.Context, req *api.PutRequest) (*api.PutResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
		return nil, err
	}
	if err := api.ValidateValue(req.Value); err != nil {
		return nil, err
	}
	if err := s.replicate(ctx, kv.Command{Op: kv.OpPut, Key: req.Key, Value: req.Value}, req.Session); err != nil {
		return nil, err
	}
	return &api.PutResponse{}, nil
}

// Delete implements api.KV. A follower forwards it to the leader.
func (s *Server) Delete(ctx context.Context, req *api.DeleteRequest) (*api.DeleteResponse, error) {
	resp, err := s.leaderDelete(ctx, req)
	return viaLeader(resp, err, func(addr string) (*api.DeleteResponse, error) {
		return s.fwd.Delete(ctx, addr, req)
	})
}

// leaderDelete runs a Delete on this node, if it is the leader.
func (s *Server) leaderDelete(ctx context.Context, req *api.DeleteRequest) (*api.DeleteResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
		return nil, err
	}
	if err := s.replicate(ctx, kv.Command{Op: kv.OpDelete, Key: req.Key}, req.Session); err != nil {
		return nil, err
	}
	return &api.DeleteResponse{}, nil
}

// readBarrier returns once this node may answer a read from its store: once
// it has applied the read index. A leader computes that index itself; a
// follower asks the leader for it (a follower read, dissertation §6.4).
func (s *Server) readBarrier(ctx context.Context) error {
	read, err := s.leaderReadIndex(ctx)
	read, err = viaLeader(read, err, func(addr string) (*transport.ReadIndexResponse, error) {
		return s.fwd.ReadIndex(ctx, addr)
	})
	if err != nil {
		return err
	}
	return s.apiError(s.node.WaitApplied(ctx, read.Index))
}

// leaderReadIndex returns a read index, if this node is the leader.
func (s *Server) leaderReadIndex(ctx context.Context) (*transport.ReadIndexResponse, error) {
	index, err := s.node.ReadIndex(ctx)
	if err != nil {
		return nil, s.apiError(err)
	}
	return &transport.ReadIndexResponse{Index: index}, nil
}

// replicate commits c, tagged with the client's session, through Raft and
// waits until this node has applied it. A duplicate of an applied write
// succeeds without changing anything.
func (s *Server) replicate(ctx context.Context, c kv.Command, sess api.Session) error {
	if err := api.ValidateSession(sess); err != nil {
		return err
	}
	c.ClientID, c.Seq, c.FirstPending = sess.ClientID, sess.Seq, sess.FirstPending
	data, err := c.Encode()
	if err != nil {
		return err
	}
	return s.apiError(s.node.Propose(ctx, data))
}

// apiError maps a raft or context error to the *api.Error a client sees.
// It returns nil for nil, and non-raft errors unchanged.
func (s *Server) apiError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, raft.ErrNotLeader):
		leader := s.node.Status().Leader
		if leader == "" {
			return api.Errorf(api.CodeUnavailable, "%v", errNoLeader)
		}
		return &api.Error{Code: api.CodeNotLeader, Message: "this node is not the leader", Leader: s.cfg.Peers[leader]}
	case errors.Is(err, raft.ErrDropped), errors.Is(err, raft.ErrStopped),
		errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return api.Errorf(api.CodeUnavailable, "not confirmed by a majority: %v", err)
	default:
		return err
	}
}

// Status implements api.KV.
func (s *Server) Status(context.Context, *api.StatusRequest) (*api.StatusResponse, error) {
	st := s.node.Status()
	return &api.StatusResponse{
		ID:           st.ID,
		Role:         st.Role.String(),
		Term:         st.Term,
		Leader:       s.cfg.Peers[st.Leader],
		CommitIndex:  st.CommitIndex,
		AppliedIndex: st.Applied,
		LastIndex:    st.LastIndex,
	}, nil
}

// viaLeader passes on a local result, unless it is NOT_LEADER: then it
// returns forward's result for the leader's address instead. If the leader
// has stepped down meanwhile, the answer is UNAVAILABLE rather than
// NOT_LEADER, so the client retries through this node, which will soon know
// the new leader, instead of being sent elsewhere.
func viaLeader[Resp any](resp *Resp, err error, forward func(leaderAddr string) (*Resp, error)) (*Resp, error) {
	leader, ok := notLeader(err)
	if !ok {
		return resp, err
	}
	resp, err = forward(leader)
	if _, ok := notLeader(err); ok {
		return nil, api.Errorf(api.CodeUnavailable, "leader changed while forwarding; retry")
	}
	return resp, err
}

// notLeader reports whether err is NOT_LEADER, and the leader it names.
func notLeader(err error) (string, bool) {
	var apiErr *api.Error
	if errors.As(err, &apiErr) && apiErr.Code == api.CodeNotLeader {
		return apiErr.Leader, true
	}
	return "", false
}

// leaderOnly serves the forwarding endpoints (transport.Leader): the same
// operations as the client API, run only if this node leads and never
// forwarded again, so a request takes at most one extra hop.
type leaderOnly struct{ s *Server }

func (l leaderOnly) ReadIndex(ctx context.Context, _ *transport.ReadIndexRequest) (*transport.ReadIndexResponse, error) {
	return l.s.leaderReadIndex(ctx)
}

func (l leaderOnly) Put(ctx context.Context, req *api.PutRequest) (*api.PutResponse, error) {
	return l.s.leaderPut(ctx, req)
}

func (l leaderOnly) Delete(ctx context.Context, req *api.DeleteRequest) (*api.DeleteResponse, error) {
	return l.s.leaderDelete(ctx, req)
}
