//go:build integration

package server

// Stage 5 against the development Headscale: a bulk deletion backs up the
// real database through the read-only connection, then deletes over gRPC.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"

	"github.com/a1is3n/hs-panel/internal/hsdb"
)

func TestIntegrationCleanupDeleteBacksUpFirst(t *testing.T) {
	hn, hs := itHarness(t)
	dbPath := os.Getenv("HS_PANEL_IT_DB")
	if dbPath == "" {
		t.Skip("HS_PANEL_IT_DB not set")
	}
	ctx := context.Background()
	db, err := hsdb.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	dir := filepath.Join(t.TempDir(), "backups")
	hn.srv.DB = db
	hn.srv.Cleanup = CleanupConfig{OfflineWarn: 14 * 24 * time.Hour, OfflineRemove: 30 * 24 * time.Hour,
		DuplicateStale: 7 * 24 * time.Hour, BackupDir: dir, KeepBackups: 3}

	suffix := rnd(t)
	user, err := hs.API().CreateUser(ctx, &v1.CreateUserRequest{Name: "it-clean-" + suffix})
	if err != nil {
		t.Fatal(err)
	}
	var nodeID uint64
	t.Cleanup(func() {
		if nodeID != 0 {
			_, _ = hs.API().DeleteNode(ctx, &v1.DeleteNodeRequest{NodeId: nodeID})
		}
		_, _ = hs.API().DeleteUser(ctx, &v1.DeleteUserRequest{Id: user.GetUser().GetId()})
	})
	authID := "hskey-authreq-" + rnd(t) + rnd(t) + rnd(t)
	if _, err := hs.API().DebugCreateNode(ctx, &v1.DebugCreateNodeRequest{
		User: user.GetUser().GetName(), Key: authID, Name: "it-clean-" + suffix,
	}); err != nil {
		t.Fatal(err)
	}
	reg, err := hs.API().AuthRegister(ctx, &v1.AuthRegisterRequest{User: user.GetUser().GetName(), AuthId: authID})
	if err != nil {
		t.Fatal(err)
	}
	nodeID = reg.GetNode().GetId()
	name := reg.GetNode().GetGivenName()

	sess, csrf := hn.login("admin", "admin-pass")
	body, _ := json.Marshal(map[string]any{"nodes": []map[string]any{{"id": nodeID, "name": name}}})
	w := hn.do(req{method: "POST", path: "/api/v1/cleanup/delete", body: string(body), cookie: sess, csrf: csrf})
	if w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	res := decode[struct {
		Backup  string         `json:"backup"`
		Results []deleteResult `json:"results"`
	}](t, w.Body.Bytes())
	if len(res.Results) != 1 || !res.Results[0].OK {
		t.Fatalf("results: %+v", res)
	}
	if _, err := hs.API().GetNode(ctx, &v1.GetNodeRequest{NodeId: nodeID}); err == nil {
		t.Fatal("node still in Headscale")
	}
	deleted := nodeID
	nodeID = 0

	// The backup was taken before the deletion: the node is still in it.
	b, err := hsdb.Open(ctx, filepath.Join(dir, res.Backup))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	extras, err := b.NodeExtras(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := extras[deleted]; !ok {
		t.Fatalf("deleted node %d missing from the backup", deleted)
	}
	if st, _ := os.Stat(filepath.Join(dir, res.Backup)); st.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode %v", st.Mode())
	}
}
