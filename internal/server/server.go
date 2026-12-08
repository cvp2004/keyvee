package server

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/cvp2004/keyvee/internal/kv"
	"github.com/cvp2004/keyvee/internal/transport"
)

// Config is everything needed to build a node.
type Config struct {
	// Addr is the host:port to listen on. Ignored when Listener is set.
	Addr string
	// Listener, if set, is used instead of listening on Addr. Tests pass a
	// listener on port 0.
	Listener net.Listener
}

// Server is one keyvee node. It implements api.KV.
type Server struct {
	cfg   Config
	store *kv.Store
}

// New builds a Server from cfg. It starts nothing; call Run.
func New(cfg Config) (*Server, error) {
	if cfg.Listener == nil && cfg.Addr == "" {
		return nil, errors.New("server: Addr or Listener is required")
	}
	return &Server{cfg: cfg, store: kv.New()}, nil
}

// Run serves requests until ctx is cancelled, then shuts down gracefully.
func (s *Server) Run(ctx context.Context) error {
	ln := s.cfg.Listener
	if ln == nil {
		var err error
		if ln, err = new(net.ListenConfig).Listen(ctx, "tcp", s.cfg.Addr); err != nil {
			return fmt.Errorf("listen: %w", err)
		}
	}
	return transport.Serve(ctx, ln, transport.NewHandler(s, nil))
}
