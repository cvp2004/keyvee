package server

import (
	"context"
	"errors"

	"github.com/cvp2004/keyvee/api"
	"github.com/cvp2004/keyvee/internal/kv"
	"github.com/cvp2004/keyvee/internal/raft"
)

// Compile-time check that *Server implements api.KV.
var _ api.KV = (*Server)(nil)

// Get implements api.KV. It is linearizable: only a leader that has just
// confirmed its leadership answers, and only after applying every write
// committed before the read arrived (raft.Node.ReadIndex).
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

// Put implements api.KV.
func (s *Server) Put(ctx context.Context, req *api.PutRequest) (*api.PutResponse, error) {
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

// Delete implements api.KV.
func (s *Server) Delete(ctx context.Context, req *api.DeleteRequest) (*api.DeleteResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
		return nil, err
	}
	if err := s.replicate(ctx, kv.Command{Op: kv.OpDelete, Key: req.Key}, req.Session); err != nil {
		return nil, err
	}
	return &api.DeleteResponse{}, nil
}

// readBarrier returns once this node may answer a read from its store.
func (s *Server) readBarrier(ctx context.Context) error {
	index, err := s.node.ReadIndex(ctx)
	if err != nil {
		return s.apiError(err)
	}
	return s.apiError(s.node.WaitApplied(ctx, index))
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
