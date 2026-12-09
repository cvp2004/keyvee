package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/cvp2004/keyvee/client"
)

// fakeKV is an in-memory stand-in for a cluster, so CLI tests need no server.
type fakeKV map[string][]byte

func (f fakeKV) Get(_ context.Context, key string) ([]byte, error) {
	v, ok := f[key]
	if !ok {
		return nil, client.ErrNotFound
	}
	return v, nil
}

func (f fakeKV) Put(_ context.Context, key string, value []byte) error {
	f[key] = value
	return nil
}

func (f fakeKV) Delete(_ context.Context, key string) error {
	delete(f, key)
	return nil
}

func (f fakeKV) Status(context.Context) []client.NodeStatus {
	return []client.NodeStatus{
		{Endpoint: "localhost:7001", ID: "n1", Role: "leader", Term: 2, Leader: "localhost:7001", CommitIndex: 9, AppliedIndex: 9},
		{Endpoint: "localhost:7002", Err: client.ErrUnavailable},
	}
}

// runCLI runs the CLI against store and returns the exit code and outputs.
func runCLI(store fakeKV, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	e := env{
		stdout: &out,
		stderr: &errOut,
		dial:   func([]string) (kv, error) { return store, nil },
	}
	code = run(context.Background(), args, e)
	return code, out.String(), errOut.String()
}

func TestPutGetDelete(t *testing.T) {
	store := fakeKV{}

	if code, _, stderr := runCLI(store, "put", "name", "alice"); code != exitOK {
		t.Fatalf("put: exit %d, stderr %q", code, stderr)
	}
	if code, stdout, _ := runCLI(store, "get", "name"); code != exitOK || stdout != "alice\n" {
		t.Fatalf("get: exit %d, stdout %q; want 0, %q", code, stdout, "alice\n")
	}
	if code, _, stderr := runCLI(store, "delete", "name"); code != exitOK {
		t.Fatalf("delete: exit %d, stderr %q", code, stderr)
	}
	code, _, stderr := runCLI(store, "get", "name")
	if code != exitError || !strings.Contains(stderr, "not found") {
		t.Fatalf("get after delete: exit %d, stderr %q; want 1 and a not-found message", code, stderr)
	}
}

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"no command", nil, exitUsage},
		{"unknown command", []string{"evolve"}, exitUsage},
		{"too few args", []string{"put", "name"}, exitUsage},
		{"too many args", []string{"get", "a", "b"}, exitUsage},
		{"bad flag", []string{"-nope", "get", "a"}, exitUsage},
		{"help command", []string{"help"}, exitOK},
		{"help flag", []string{"-h"}, exitOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code, _, _ := runCLI(fakeKV{}, tt.args...); code != tt.want {
				t.Errorf("exit %d, want %d", code, tt.want)
			}
		})
	}
}

func TestStatusShowsEveryNode(t *testing.T) {
	code, stdout, _ := runCLI(fakeKV{}, "status")
	if code != exitOK || !strings.Contains(stdout, "n1") || !strings.Contains(stdout, "leader") ||
		!strings.Contains(stdout, "unreachable") {
		t.Fatalf("status: exit %d, stdout:\n%s", code, stdout)
	}
}

// runSession runs the shell command against store, feeding it input.
func runSession(store fakeKV, input string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	e := env{
		stdin:  strings.NewReader(input),
		stdout: &out,
		stderr: &errOut,
		dial:   func([]string) (kv, error) { return store, nil },
	}
	code = run(context.Background(), []string{"shell"}, e)
	return code, out.String(), errOut.String()
}

func TestShellRunsCommandsUntilExit(t *testing.T) {
	store := fakeKV{}
	input := "put name alice with spaces\n" +
		"get name\n" +
		"delete name\n" +
		"get name\n" +
		"bogus\n" +
		"put onlykey\n" +
		"shell\n" +
		"\n" +
		"exit\n" +
		"put after exit\n"
	code, stdout, stderr := runSession(store, input)
	if code != exitOK {
		t.Fatalf("exit code %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "alice with spaces\n") {
		t.Errorf("stdout lacks the value with spaces:\n%s", stdout)
	}
	for _, want := range []string{"not found", `unknown command "bogus"`, "usage: put <key> <value>", `unknown command "shell"`} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	if _, ok := store["after"]; ok {
		t.Error("a command after exit ran")
	}
}

func TestShellEndsAtEndOfInput(t *testing.T) {
	store := fakeKV{}
	code, stdout, _ := runSession(store, "put a 1\nhelp")
	if code != exitOK || string(store["a"]) != "1" || !strings.Contains(stdout, "put <key> <value>") {
		t.Fatalf("exit %d, store %v, stdout:\n%s", code, store, stdout)
	}
}

func TestSplitArgs(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want []string
		ok   bool
	}{
		{"k v", 2, []string{"k", "v"}, true},
		{"  k   a b  ", 2, []string{"k", "a b"}, true},
		{"k", 2, nil, false},
		{"k", 1, []string{"k"}, true},
		{"", 1, nil, false},
		{"", 0, nil, true},
		{"extra", 0, nil, false},
	}
	for _, tt := range tests {
		got, ok := splitArgs(tt.in, tt.n)
		if ok != tt.ok || !slices.Equal(got, tt.want) {
			t.Errorf("splitArgs(%q, %d) = %q, %v; want %q, %v", tt.in, tt.n, got, ok, tt.want, tt.ok)
		}
	}
}
