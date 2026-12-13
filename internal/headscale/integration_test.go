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
