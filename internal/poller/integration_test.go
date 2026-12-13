//go:build integration

package poller

// Watches a real Tailscale client (dev/clients.sh up) go offline and come back
// through the development Headscale. Never point this at a production server.

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/a1is3n/hs-panel/internal/headscale"
	"github.com/a1is3n/hs-panel/internal/hsdb"
	"github.com/a1is3n/hs-panel/internal/store"
)

const clientContainer = "hs-panel-dev-client-a"

func TestIntegrationClientOfflineOnline(t *testing.T) {
	addr, keyFile := os.Getenv("HS_PANEL_IT_GRPC_ADDR"), os.Getenv("HS_PANEL_IT_API_KEY_FILE")
	if addr == "" || keyFile == "" || os.Getenv("HS_PANEL_IT_CLIENTS") != "1" {
		t.Skip("needs the dev Headscale and HS_PANEL_IT_CLIENTS=1 (dev/clients.sh up)")
	}
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	hs, err := headscale.New(headscale.Options{GRPCAddr: addr, Insecure: true, APIKey: strings.TrimSpace(string(key)), Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer hs.Close()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &Poller{Source: hs, Store: st, Interval: 10 * time.Second, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if path := os.Getenv("HS_PANEL_IT_DB"); path != "" {
		db, err := hsdb.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		p.Extras = db
	}

	nodes, err := hs.ListNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var id uint64
	for _, n := range nodes {
		if n.GetGivenName() == "client-a" && n.GetOnline() {
			id = n.GetId()
		}
	}
	if id == 0 {
		t.Fatal("client-a is not online: run dev/clients.sh up")
	}
	p.PollOnce(ctx) // baseline

	docker := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
			t.Fatalf("docker %v: %v %s", args, err, out)
		}
	}
	waitFor := func(typ string, limit time.Duration) {
		t.Helper()
		begin := time.Now()
		deadline := begin.Add(limit)
		for time.Now().Before(deadline) {
			p.PollOnce(ctx)
			evs, err := st.ListNodeEvents(ctx, store.EventQuery{NodeID: id, Types: []string{typ}})
			if err != nil {
				t.Fatal(err)
			}
			if len(evs) > 0 {
				t.Logf("%s event after %s", typ, time.Since(begin).Round(time.Second))
				return
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("no %s event within %s", typ, limit)
	}

	docker("stop", clientContainer)
	t.Cleanup(func() { _ = exec.Command("docker", "start", clientContainer).Run() })
	waitFor(EventOffline, time.Minute)

	docker("start", clientContainer)
	waitFor(EventOnline, 2*time.Minute)
}
