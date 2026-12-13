//go:build integration

package headscale

// Integration tests against the development Headscale started by `make dev-up`.
// They never target a production instance: the address and key come from
// HS_PANEL_IT_GRPC_ADDR / HS_PANEL_IT_API_KEY_FILE (see Makefile).

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func itClient(t *testing.T) *Client {
	t.Helper()
	addr := os.Getenv("HS_PANEL_IT_GRPC_ADDR")
	keyFile := os.Getenv("HS_PANEL_IT_API_KEY_FILE")
	if addr == "" || keyFile == "" {
		t.Skip("HS_PANEL_IT_GRPC_ADDR / HS_PANEL_IT_API_KEY_FILE not set")
	}
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{
		GRPCAddr: addr, Insecure: true, APIKey: strings.TrimSpace(string(key)),
		HTTPURL: os.Getenv("HS_PANEL_IT_HTTP_URL"), Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestIntegrationHealth(t *testing.T) {
	h := itClient(t).Health(context.Background())
	if !h.GRPCOK || !h.DatabaseOK {
		t.Fatalf("dev Headscale unhealthy: %+v", h)
	}
	if want := os.Getenv("HS_PANEL_IT_HTTP_URL"); want != "" && !strings.HasPrefix(h.Version, "v0.29") {
		t.Fatalf("unexpected version %q", h.Version)
	}
}

func TestIntegrationListNodesAndUsers(t *testing.T) {
	c := itClient(t)
	nodes, err := c.ListNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) == 0 {
		t.Fatal("no nodes; run dev/seed.sh")
	}
	users, err := c.ListUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(users) == 0 {
		t.Fatal("no users; run dev/seed.sh")
	}
}

// TestIntegrationPing reads the real debug ping page (HS_PANEL_IT_DEBUG_URL,
// the dev debug-proxy). With HS_PANEL_IT_CLIENTS=1 it also pings a real client.
func TestIntegrationPing(t *testing.T) {
	debugURL := os.Getenv("HS_PANEL_IT_DEBUG_URL")
	if debugURL == "" {
		t.Skip("HS_PANEL_IT_DEBUG_URL not set")
	}
	c := itClient(t)
	p, err := NewPinger(debugURL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	nodes, err := c.ListNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var offline, client uint64
	for _, n := range nodes {
		switch {
		case n.GetGivenName() == "client-a" && n.GetOnline():
			client = n.GetId()
		case !n.GetOnline() && offline == 0:
			offline = n.GetId()
		}
	}
	if offline == 0 {
		t.Fatal("no offline node in the dev data")
	}
	if r, err := p.Ping(ctx, offline); err != nil || r.Status != PingNotConnected {
		t.Fatalf("offline node %d: %+v %v", offline, r, err)
	}
	if _, err := p.Ping(ctx, 999999); !IsPingNotFound(err) {
		t.Fatalf("unknown node: %v", err)
	}
	if os.Getenv("HS_PANEL_IT_CLIENTS") != "1" {
		return
	}
	if client == 0 {
		t.Fatal("client-a is not online: run dev/clients.sh up")
	}
	r, err := p.Ping(ctx, client)
	if err != nil || r.Status != PingOK || r.Latency <= 0 {
		t.Fatalf("client-a: %+v %v", r, err)
	}
	t.Logf("client-a answered in %s", r.Latency)
}
