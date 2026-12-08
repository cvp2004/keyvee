// Command keyveed runs a keyvee server node.
//
// Usage:
//
//	keyveed -id n1 -peers n1=localhost:7001,n2=localhost:7002,n3=localhost:7003 [-data-dir data/n1]
//
// Every node of a cluster gets the same -peers list and its own -id.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/cvp2004/keyvee/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "keyveed:", err)
		os.Exit(1)
	}
}

// run parses args into a server config and runs the server until ctx ends.
func run(ctx context.Context, args []string) error {
	cfg, err := parseFlags(args)
	if err != nil {
		return err
	}
	cfg.Logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	srv, err := server.New(cfg)
	if err != nil {
		return err
	}
	return srv.Run(ctx)
}

func parseFlags(args []string) (server.Config, error) {
	var (
		cfg   server.Config
		peers string
	)
	fs := flag.NewFlagSet("keyveed", flag.ContinueOnError)
	fs.StringVar(&cfg.ID, "id", "n1", "this node's ID; must appear in -peers")
	fs.StringVar(&peers, "peers", "n1=localhost:7001", "every node as id=host:port, comma-separated")
	fs.StringVar(&cfg.DataDir, "data-dir", "", "directory for the WAL and snapshot (default data/<id>)")
	if err := fs.Parse(args); err != nil {
		return server.Config{}, err
	}
	if cfg.DataDir == "" {
		cfg.DataDir = filepath.Join("data", cfg.ID)
	}
	var err error
	cfg.Peers, err = parsePeers(peers)
	return cfg, err
}

// parsePeers parses "n1=host:port,n2=host:port" into a map.
func parsePeers(s string) (map[string]string, error) {
	peers := map[string]string{}
	for _, pair := range strings.Split(s, ",") {
		id, addr, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || id == "" || addr == "" {
			return nil, fmt.Errorf("bad -peers entry %q: want id=host:port", pair)
		}
		if _, dup := peers[id]; dup {
			return nil, fmt.Errorf("node %q appears twice in -peers", id)
		}
		peers[id] = addr
	}
	return peers, nil
}
