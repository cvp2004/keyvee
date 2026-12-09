// Command keyvee is the command-line client for a keyvee cluster.
//
// Usage:
//
//	keyvee [flags] <command> [args]
//
// Run "keyvee help" for the list of commands.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/cvp2004/keyvee/client"
)

// kv is what the CLI needs from a client. It's declared here, where it's
// used, so tests can swap in a fake. *client.Client satisfies it.
type kv interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Put(ctx context.Context, key string, value []byte) error
	Delete(ctx context.Context, key string) error
	Status(ctx context.Context) []client.NodeStatus
}

// Compile-time check that *client.Client implements kv.
var _ kv = (*client.Client)(nil)

// command is one CLI subcommand.
type command struct {
	name  string
	args  []string // argument names, for usage text and arg-count checks
	about string
	run   func(ctx context.Context, t term, args []string) error
	// interactive commands run until the user quits: -timeout then applies
	// to each command they run, not to the whole session.
	interactive bool
}

// term is what a command works with: one client, and the terminal.
type term struct {
	c         kv
	endpoints []string
	in        io.Reader
	out       io.Writer
	errOut    io.Writer
	timeout   time.Duration // -timeout, for commands an interactive one runs
	commands  []command     // what an interactive command may run
}

var commands = []command{
	{
		name: "put", args: []string{"key", "value"}, about: "store value under key",
		run: func(ctx context.Context, t term, args []string) error {
			return t.c.Put(ctx, args[0], []byte(args[1]))
		},
	},
	{
		name: "get", args: []string{"key"}, about: "print the value stored under key",
		run: func(ctx context.Context, t term, args []string) error {
			v, err := t.c.Get(ctx, args[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(t.out, "%s\n", v)
			return err
		},
	},
	{
		name: "delete", args: []string{"key"}, about: "remove key",
		run: func(ctx context.Context, t term, args []string) error {
			return t.c.Delete(ctx, args[0])
		},
	},
	{
		name: "status", about: "show every node's role, term and progress",
		run: func(ctx context.Context, t term, _ []string) error {
			return printStatus(t.out, t.c.Status(ctx))
		},
	},
	{
		name: "shell", about: "start an interactive session on the endpoints",
		run: runShell, interactive: true,
	},
}

// Exit codes.
const (
	exitOK    = 0
	exitError = 1 // the command ran and failed
	exitUsage = 2 // the command line was wrong
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], env{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, dial: dialCluster})
	stop()
	os.Exit(code)
}

// env is everything the CLI uses from outside the process. Tests replace it.
type env struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	dial   func(endpoints []string) (kv, error)
}

// dialCluster connects to a real cluster.
func dialCluster(endpoints []string) (kv, error) {
	c, err := client.New(endpoints)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// invocation is a fully parsed command line.
type invocation struct {
	endpoints []string
	timeout   time.Duration
	cmd       command
	args      []string
}

// run is the whole CLI. It returns an exit code instead of calling os.Exit,
// so tests can call it directly.
func run(ctx context.Context, args []string, e env) int {
	inv, code, ok := parse(args, e.stdout, e.stderr)
	if !ok {
		return code
	}

	c, err := e.dial(inv.endpoints)
	if err != nil {
		fmt.Fprintln(e.stderr, "keyvee:", err)
		return exitError
	}

	t := term{c: c, endpoints: inv.endpoints, in: e.stdin, out: e.stdout, errOut: e.stderr,
		timeout: inv.timeout, commands: commands}
	if !inv.cmd.interactive {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, inv.timeout)
		defer cancel()
	}
	if err := inv.cmd.run(ctx, t, inv.args); err != nil {
		fmt.Fprintln(e.stderr, "keyvee:", err)
		return exitError
	}
	return exitOK
}

// parse turns args into an invocation. If ok is false, the CLI must stop and
// exit with code; any help or usage text has already been printed.
func parse(args []string, stdout, stderr io.Writer) (inv invocation, code int, ok bool) {
	fs := flag.NewFlagSet("keyvee", flag.ContinueOnError)
	fs.SetOutput(stderr)
	endpoints := fs.String("endpoints", "localhost:7001", "comma-separated server addresses")
	timeout := fs.Duration("timeout", 5*time.Second, "time limit for the command")
	fs.Usage = func() { printUsage(stderr, fs) }

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return invocation{}, exitOK, false
		}
		return invocation{}, exitUsage, false
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return invocation{}, exitUsage, false
	}

	name, cmdArgs := fs.Arg(0), fs.Args()[1:]
	if name == "help" {
		printUsage(stdout, fs)
		return invocation{}, exitOK, false
	}
	cmd, found := findCommand(name)
	if !found {
		fmt.Fprintf(stderr, "keyvee: unknown command %q (run \"keyvee help\")\n", name)
		return invocation{}, exitUsage, false
	}
	if len(cmdArgs) != len(cmd.args) {
		fmt.Fprintf(stderr, "usage: keyvee %s\n", cmd.synopsis())
		return invocation{}, exitUsage, false
	}

	inv = invocation{
		endpoints: strings.Split(*endpoints, ","),
		timeout:   *timeout,
		cmd:       cmd,
		args:      cmdArgs,
	}
	return inv, exitOK, true
}

func findCommand(name string) (command, bool) {
	return lookup(commands, name)
}

func lookup(cmds []command, name string) (command, bool) {
	for _, c := range cmds {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// synopsis returns e.g. "put <key> <value>".
func (c command) synopsis() string {
	parts := []string{c.name}
	for _, a := range c.args {
		parts = append(parts, "<"+a+">")
	}
	return strings.Join(parts, " ")
}

func printUsage(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintln(w, "usage: keyvee [flags] <command> [args]")
	fmt.Fprintln(w, "\ncommands:")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-24s %s\n", c.synopsis(), c.about)
	}
	fmt.Fprintf(w, "  %-24s %s\n", "help", "show this help")
	fmt.Fprintln(w, "\nflags:")
	fs.SetOutput(w)
	fs.PrintDefaults()
}
