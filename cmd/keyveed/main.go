// Command keyveed runs a keyvee server node.
//
// Usage:
//
//	keyveed [-addr host:port]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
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
	srv, err := server.New(cfg)
	if err != nil {
		return err
	}
	return srv.Run(ctx)
}

func parseFlags(args []string) (server.Config, error) {
	var cfg server.Config
	fs := flag.NewFlagSet("keyveed", flag.ContinueOnError)
	fs.StringVar(&cfg.Addr, "addr", "localhost:7001", "host:port to serve clients on")
	if err := fs.Parse(args); err != nil {
		return server.Config{}, err
	}
	return cfg, nil
}
