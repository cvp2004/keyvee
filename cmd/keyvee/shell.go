package main

import (
	"bufio"
	"context"
	"fmt"
	"strings"
)

// runShell is the shell command: a prompt that runs commands until the
// user types exit, input ends, or ctx is cancelled (Ctrl+C). Every command
// uses the same client, so the session keeps its client ID and its
// knowledge of the leader from one command to the next.
func runShell(ctx context.Context, t term, _ []string) error {
	where := strings.Join(t.endpoints, ",")
	fmt.Fprintf(t.out, "keyvee session on %s. Type help for commands, exit to leave.\n", where)
	_ = printStatus(t.out, t.c.Status(ctx))

	lines, stop := readLines(t)
	defer stop()
	for {
		fmt.Fprintf(t.out, "keyvee@%s> ", where)
		var l line
		select {
		case <-ctx.Done():
			fmt.Fprintln(t.out)
			return nil
		case l = <-lines:
		}
		if l.eof {
			fmt.Fprintln(t.out)
			return l.err
		}
		if quit := runLine(ctx, t, l.text); quit {
			return nil
		}
	}
}

// line is one line of input, or the end of input (eof, with err set if
// reading failed).
type line struct {
	text string
	eof  bool
	err  error
}

// readLines reads t.in on its own goroutine, so the shell can stop on
// Ctrl+C while waiting for a line. Call stop when done reading.
func readLines(t term) (lines <-chan line, stop func()) {
	out, done := make(chan line), make(chan struct{})
	go func() {
		sc := bufio.NewScanner(t.in)
		for sc.Scan() {
			select {
			case out <- line{text: sc.Text()}:
			case <-done:
				return
			}
		}
		select {
		case out <- line{eof: true, err: sc.Err()}:
		case <-done:
		}
	}()
	return out, func() { close(done) }
}

// runLine runs one shell line and reports whether the user asked to quit.
// Errors are printed, not returned: a failed command doesn't end the session.
func runLine(ctx context.Context, t term, text string) (quit bool) {
	name, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	switch name {
	case "":
		return false
	case "exit", "quit":
		return true
	case "help":
		printShellHelp(t)
		return false
	}
	cmd, ok := lookup(t.commands, name)
	if !ok || cmd.interactive {
		fmt.Fprintf(t.errOut, "keyvee: unknown command %q (type help)\n", name)
		return false
	}
	args, ok := splitArgs(rest, len(cmd.args))
	if !ok {
		fmt.Fprintf(t.errOut, "usage: %s\n", cmd.synopsis())
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	if err := cmd.run(ctx, t, args); err != nil {
		fmt.Fprintln(t.errOut, "keyvee:", err)
	}
	return false
}

// splitArgs splits s into exactly n arguments separated by spaces. The last
// argument takes the rest of the line, so a value may contain spaces.
func splitArgs(s string, n int) ([]string, bool) {
	s = strings.TrimSpace(s)
	if n == 0 {
		return nil, s == ""
	}
	args := make([]string, 0, n)
	for range n - 1 {
		arg, rest, found := strings.Cut(s, " ")
		if !found {
			return nil, false
		}
		args = append(args, arg)
		s = strings.TrimSpace(rest)
	}
	if s == "" {
		return nil, false
	}
	return append(args, s), true
}

func printShellHelp(t term) {
	fmt.Fprintln(t.out, "commands:")
	for _, c := range t.commands {
		if !c.interactive {
			fmt.Fprintf(t.out, "  %-24s %s\n", c.synopsis(), c.about)
		}
	}
	fmt.Fprintf(t.out, "  %-24s %s\n", "help", "show this help")
	fmt.Fprintf(t.out, "  %-24s %s\n", "exit", "end the session")
}
