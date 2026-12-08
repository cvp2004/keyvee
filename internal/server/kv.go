package server

import (
	"context"
	"errors"

	"github.com/cvp2004/keyvee/api"
	"github.com/cvp2004/keyvee/internal/kv"
)

// Compile-time check that *Server implements api.KV.
var _ api.KV = (*Server)(nil)

// Get implements api.KV.
func (s *Server) Get(_ context.Context, req *api.GetRequest) (*api.GetResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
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
func (s *Server) Put(_ context.Context, req *api.PutRequest) (*api.PutResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
		return nil, err
	}
	if err := api.ValidateValue(req.Value); err != nil {
		return nil, err
	}
	s.store.Put(req.Key, req.Value)
	return &api.PutResponse{}, nil
}

// Delete implements api.KV.
func (s *Server) Delete(_ context.Context, req *api.DeleteRequest) (*api.DeleteResponse, error) {
	if err := api.ValidateKey(req.Key); err != nil {
		return nil, err
	}
	s.store.Delete(req.Key)
	return &api.DeleteResponse{}, nil
}
