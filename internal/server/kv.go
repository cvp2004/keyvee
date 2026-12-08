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

// Get implements api.KV. Only the leader serves reads.
func (s *Server) Get(_ context.Context, req *api.GetRequest) (*api.GetResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
		return nil, err
	}
	if st := s.node.Status(); st.Role != raft.Leader {
		return nil, s.apiError(raft.ErrNotLeader)
	}
	// TODO(stage-4): confirm leadership with a ReadIndex round first. A
	// deposed leader that hasn't noticed yet can serve a stale value here.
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
	if err := s.replicate(ctx, kv.Command{Op: kv.OpPut, Key: req.Key, Value: req.Value}); err != nil {
		return nil, err
	}
	return &api.PutResponse{}, nil
}

// Delete implements api.KV.
func (s *Server) Delete(ctx context.Context, req *api.DeleteRequest) (*api.DeleteResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
		return nil, err
	}
	if err := s.replicate(ctx, kv.Command{Op: kv.OpDelete, Key: req.Key}); err != nil {
		return nil, err
	}
	return &api.DeleteResponse{}, nil
}

// replicate commits c through Raft and waits until this node has applied it.
func (s *Server) replicate(ctx context.Context, c kv.Command) error {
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
		return api.Errorf(api.CodeUnavailable, "write not confirmed: %v", err)
	default:
		return err
	}
}
