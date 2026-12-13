//go:build integration

package server

// Drives every stage-2 endpoint through the HTTP API against the development
// Headscale (make dev-up dev-seed). Never point this at a production server.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"

	"github.com/a1is3n/hs-panel/internal/auth"
	"github.com/a1is3n/hs-panel/internal/headscale"
	"github.com/a1is3n/hs-panel/internal/store"
)

func itHarness(t *testing.T) (*harness, *headscale.Client) {
	t.Helper()
	addr, keyFile := os.Getenv("HS_PANEL_IT_GRPC_ADDR"), os.Getenv("HS_PANEL_IT_API_KEY_FILE")
	if addr == "" || keyFile == "" {
		t.Skip("HS_PANEL_IT_GRPC_ADDR / HS_PANEL_IT_API_KEY_FILE not set")
	}
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	hs, err := headscale.New(headscale.Options{GRPCAddr: addr, Insecure: true, APIKey: strings.TrimSpace(string(key)), Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hs.Close() })
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	hn := &harness{t: t, prov: &fakeProvider{}, st: st, logs: &bytes.Buffer{}, now: time.Now()}
	hn.srv = &Server{
		Version: "it", Headscale: hs, Log: slog.New(slog.NewTextHandler(hn.logs, nil)), Store: st,
		Auth: AuthConfig{Provider: hn.prov, Roles: auth.RoleMap{Admin: []string{"admins"}, Viewer: []string{"viewers"}},
			Limiter: auth.NewLimiter(5, time.Minute), IdleTimeout: time.Hour, MaxLifetime: time.Hour, CookieName: "sess"},
		HeadscaleTimeout: 10 * time.Second,
		PublicURL:        "http://127.0.0.1:18080",
		OwnAPIKeyPrefix:  APIKeyPrefix(strings.TrimSpace(string(key))),
	}
	hn.h = hn.srv.Handler()
	return hn, hs
}

func rnd(t *testing.T) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func TestIntegrationStage2(t *testing.T) {
	hn, hs := itHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	call := func(method, path string, body any) *bytesResponse {
		t.Helper()
		b := ""
		if body != nil {
			j, _ := json.Marshal(body)
			b = string(j)
		}
		w := hn.do(req{method: method, path: path, body: b, cookie: sess, csrf: csrf})
		return &bytesResponse{w.Code, w.Body.Bytes()}
	}
	suffix := rnd(t)
	userName := "it-user-" + suffix

	// --- users ---
	r := call("POST", "/api/v1/users", map[string]string{"name": userName, "display_name": "IT User"})
	if r.code != http.StatusCreated {
		t.Fatalf("create user: %d %s", r.code, r.body)
	}
	user := decode[UserView](t, r.body)
	var nodeID uint64
	// Clean up by ID: once tagged, a node no longer belongs to the user.
	t.Cleanup(func() {
		ctx := context.Background()
		if nodeID != 0 {
			_, _ = hs.API().DeleteNode(ctx, &v1.DeleteNodeRequest{NodeId: nodeID})
		}
		_, _ = hs.API().DeleteUser(ctx, &v1.DeleteUserRequest{Id: user.ID})
	})
	if r := call("POST", "/api/v1/users", map[string]string{"name": userName}); r.code != http.StatusConflict && r.code != http.StatusBadGateway {
		t.Fatalf("duplicate user: %d %s", r.code, r.body)
	}
	renamed := userName + "-r"
	if r := call("POST", fmt.Sprintf("/api/v1/users/%d/rename", user.ID), map[string]string{"name": renamed}); r.code != 200 {
		t.Fatalf("rename user: %d %s", r.code, r.body)
	}

	// --- register a pending node (what "tailscale up" + the register URL does) ---
	authID := "hskey-authreq-" + rnd(t) + rnd(t) + rnd(t)
	if _, err := hs.API().DebugCreateNode(context.Background(), &v1.DebugCreateNodeRequest{
		User: renamed, Key: authID, Name: "it-node-" + suffix, Routes: []string{"10.99.0.0/16", "0.0.0.0/0"},
	}); err != nil {
		t.Fatalf("debug create node: %v", err)
	}
	r = call("POST", "/api/v1/nodes/register", map[string]string{"user": renamed, "auth_id": "http://127.0.0.1:18080/register/" + authID})
	if r.code != 200 {
		t.Fatalf("register: %d %s", r.code, r.body)
	}
	node := decode[NodeView](t, r.body)
	nodeID = node.ID

	// User with a node cannot be deleted.
	if r := call("DELETE", fmt.Sprintf("/api/v1/users/%d", user.ID), nil); r.code != http.StatusConflict {
		t.Fatalf("delete user with node: %d %s", r.code, r.body)
	}

	// --- node operations ---
	nodePath := fmt.Sprintf("/api/v1/nodes/%d", node.ID)
	if r := call("POST", nodePath+"/rename", map[string]string{"name": "it-renamed-" + suffix}); r.code != 200 {
		t.Fatalf("rename node: %d %s", r.code, r.body)
	}
	if r := call("POST", nodePath+"/rename", map[string]string{"name": "Not A Valid Name!"}); r.code < 400 {
		t.Fatalf("invalid node name accepted: %d", r.code)
	}
	if r := call("PUT", nodePath+"/tags", map[string][]string{"tags": {"tag:router"}}); r.code != 200 {
		t.Fatalf("tags: %d %s", r.code, r.body)
	}
	r = call("GET", nodePath, nil)
	got := decode[NodeView](t, r.body)
	if got.Name != "it-renamed-"+suffix || len(got.Tags) != 1 || got.Tags[0] != "tag:router" {
		t.Fatalf("node after updates: %+v", got)
	}
	// Debug-created nodes have no Hostinfo, so Headscale reports no
	// advertised routes for them; approving still works and is checked below.
	// Advertised routes need a real client (added with the event stage).
	if r := call("PUT", nodePath+"/routes", map[string][]string{"routes": {"10.99.0.0/16"}}); r.code != 200 {
		t.Fatalf("approve route: %d %s", r.code, r.body)
	}
	routes := decode[struct{ Routes []RouteView }](t, call("GET", "/api/v1/routes", nil).body).Routes
	approved := false
	for _, rt := range routes {
		if rt.NodeID == node.ID && rt.Prefix == "10.99.0.0/16" {
			approved = rt.Approved
		}
	}
	if !approved {
		t.Fatalf("route not approved in /routes: %+v", routes)
	}
	if r := call("POST", nodePath+"/expire", nil); r.code != 200 || !decode[NodeView](t, r.body).Expired {
		t.Fatalf("expire: %d %s", r.code, r.body)
	}

	// --- pre-auth keys ---
	r = call("POST", "/api/v1/preauthkeys", map[string]any{"user_id": user.ID, "reusable": true, "expires_in": "1h"})
	if r.code != http.StatusCreated {
		t.Fatalf("create key: %d %s", r.code, r.body)
	}
	created := decode[struct {
		Secret string
		Key    PreAuthKeyView
	}](t, r.body)
	if !strings.HasPrefix(created.Secret, "hskey-auth-") {
		t.Fatalf("unexpected key format (secret redacted), prefix %q", created.Secret[:min(11, len(created.Secret))])
	}
	list := call("GET", "/api/v1/preauthkeys", nil)
	if bytes.Contains(list.body, []byte(created.Secret)) {
		t.Fatal("pre-auth key secret returned by the list endpoint")
	}
	keyPath := fmt.Sprintf("/api/v1/preauthkeys/%d", created.Key.ID)
	if r := call("POST", keyPath+"/expire", nil); r.code != http.StatusNoContent {
		t.Fatalf("expire key: %d %s", r.code, r.body)
	}
	if r := call("DELETE", keyPath, nil); r.code != http.StatusNoContent {
		t.Fatalf("delete key: %d %s", r.code, r.body)
	}

	// --- API keys: the panel's own key is listed and protected ---
	keys := decode[struct{ Keys []APIKeyView }](t, call("GET", "/api/v1/apikeys", nil).body).Keys
	own := false
	for _, k := range keys {
		own = own || k.Current
	}
	if !own {
		t.Fatalf("own API key not identified among %d keys", len(keys))
	}
	if r := call("POST", "/api/v1/apikeys/"+hn.srv.OwnAPIKeyPrefix+"/expire", nil); r.code != http.StatusConflict {
		t.Fatalf("own key expire: %d", r.code)
	}

	// --- clean up through the API ---
	if r := call("DELETE", nodePath, nil); r.code != http.StatusNoContent {
		t.Fatalf("delete node: %d %s", r.code, r.body)
	}
	if r := call("DELETE", fmt.Sprintf("/api/v1/users/%d", user.ID), nil); r.code != http.StatusNoContent {
		t.Fatalf("delete user: %d %s", r.code, r.body)
	}
	if strings.Contains(hn.logs.String(), created.Secret) {
		t.Fatal("pre-auth key in server log")
	}
}

type bytesResponse struct {
	code int
	body []byte
}

func TestIntegrationPolicy(t *testing.T) {
	hn, hs := itHarness(t)
	ctx := context.Background()
	orig, err := hs.API().GetPolicy(ctx, &v1.GetPolicyRequest{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = hs.API().SetPolicy(context.Background(), &v1.SetPolicyRequest{Policy: orig.GetPolicy()})
	})
	sess, csrf := hn.login("admin", "admin-pass")
	c := policyClient{t, hn, sess, csrf}
	cur := c.get()
	if !cur.Editable || cur.Policy != orig.GetPolicy() {
		t.Fatalf("dev policy not editable/readable: %+v", cur.Editable)
	}

	// Headscale itself rejects these; nothing is saved.
	for _, bad := range []string{
		`{"acls": [{"action": "accept", "src": ["group:does-not-exist"], "dst": ["*:*"]}]}`,
		`{"acls": [`,
		`{"acls": [{"action": "accept", "src": ["nobody-here@"], "dst": ["*:*"]}], "tagOwners": {"tag:x": ["group:missing"]}}`,
	} {
		if code, body := c.save(bad, cur.SHA256, ""); code != 400 || body["error"] != "invalid_policy" {
			t.Errorf("invalid policy %q: %d %v", bad, code, body)
		}
	}
	if after, _ := hs.API().GetPolicy(ctx, &v1.GetPolicyRequest{}); after.GetPolicy() != orig.GetPolicy() {
		t.Fatal("an invalid policy reached Headscale")
	}

	changed := orig.GetPolicy() + "\n// integration test " + rnd(t) + "\n"
	if code, body := c.save(changed, cur.SHA256, "it"); code != 200 {
		t.Fatalf("save: %d %v", code, body)
	}
	if now, _ := hs.API().GetPolicy(ctx, &v1.GetPolicyRequest{}); now.GetPolicy() != changed {
		t.Fatal("saved policy not in Headscale")
	}
	vers, _ := hn.st.ListPolicyVersions(ctx, 0)
	if len(vers) != 2 {
		t.Fatalf("versions: %+v", vers)
	}
	b, _ := json.Marshal(map[string]string{"base_sha256": store.PolicyHash(changed)})
	w := hn.do(req{method: "POST", path: fmt.Sprintf("/api/v1/policy/versions/%d/restore", vers[1].ID), body: string(b), cookie: sess, csrf: csrf})
	if w.Code != 200 {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	if now, _ := hs.API().GetPolicy(ctx, &v1.GetPolicyRequest{}); now.GetPolicy() != orig.GetPolicy() {
		t.Fatal("restore did not bring back the original policy")
	}
}
