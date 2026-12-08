package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"testing"
)

// TestRunServesHTTPUntilCancelled starts a real server on port 0 and checks
// a Put/Get round trip over HTTP, then a clean shutdown.
func TestRunServesHTTPUntilCancelled(t *testing.T) {
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{Listener: ln})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()

	base := "http://" + ln.Addr().String()
	postJSON(t, base+"/v1/Put", `{"key":"x","value":"NQ=="}`)
	if got := postJSON(t, base+"/v1/Get", `{"key":"x"}`); got["value"] != "NQ==" {
		t.Fatalf("Get value = %v, want NQ==", got["value"])
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run returned %v, want nil after cancel", err)
	}
}

func postJSON(t *testing.T, url, body string) map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s = %d, %v", url, resp.StatusCode, err)
	}
	return out
}
