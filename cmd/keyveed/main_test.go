package main

import (
	"maps"
	"testing"
)

func TestParsePeers(t *testing.T) {
	got, err := parsePeers("n1=localhost:7001, n2=localhost:7002")
	want := map[string]string{"n1": "localhost:7001", "n2": "localhost:7002"}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("parsePeers = %v, %v; want %v", got, err, want)
	}
}

func TestParsePeersRejectsBadInput(t *testing.T) {
	for _, in := range []string{"", "n1", "n1=", "=a:1", "n1=a:1,n1=b:2"} {
		if _, err := parsePeers(in); err == nil {
			t.Errorf("parsePeers(%q) succeeded, want error", in)
		}
	}
}
