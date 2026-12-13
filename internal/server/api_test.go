package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"

	"github.com/a1is3n/hs-panel/internal/store"
)

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v
}

func TestNodeListWithExtras(t *testing.T) {
	hn := newHarness(t)
	sess, _ := hn.login("viewer", "viewer-pass")
	w := hn.do(req{path: "/api/v1/nodes", cookie: sess})
	if w.Code != 200 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	body := decode[struct{ Nodes []NodeView }](t, w.Body.Bytes())
	if len(body.Nodes) != 1 {
		t.Fatalf("nodes: %+v", body.Nodes)
	}
	n := body.Nodes[0]
	if n.Name != "alice-laptop" || n.User.Name != "alice" || !n.Online || n.Extra == nil || n.Extra.ClientVersion != "1.92.3" {
		t.Fatalf("node view: %+v", n)
	}
	if n.LastSeen != nil {
		t.Fatal("unset timestamp must be null, not year 1")
	}
	if w := hn.do(req{path: "/api/v1/nodes/999", cookie: sess}); w.Code != http.StatusNotFound {
		t.Fatalf("missing node: %d", w.Code)
	}
}

func TestViewerCannotWrite(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("viewer", "viewer-pass")
	writes := []req{
		{method: "POST", path: "/api/v1/nodes/10/rename", body: `{"name":"x"}`},
		{method: "POST", path: "/api/v1/nodes/10/expire"},
		{method: "DELETE", path: "/api/v1/nodes/10"},
		{method: "PUT", path: "/api/v1/nodes/10/tags", body: `{"tags":[]}`},
		{method: "PUT", path: "/api/v1/nodes/10/routes", body: `{"routes":[]}`},
		{method: "POST", path: "/api/v1/nodes/register", body: `{"user":"a","auth_id":"b"}`},
		{method: "POST", path: "/api/v1/users", body: `{"name":"x"}`},
		{method: "DELETE", path: "/api/v1/users/2"},
		{method: "POST", path: "/api/v1/preauthkeys", body: `{"user_id":1,"expires_in":"1h"}`},
		{method: "DELETE", path: "/api/v1/apikeys/otherprefix1"},
		{method: "GET", path: "/api/v1/apikeys"},
	}
	for _, r := range writes {
		r.cookie, r.csrf = sess, csrf
		if w := hn.do(r); w.Code != http.StatusForbidden {
			t.Errorf("%s %s as viewer: %d", r.method, r.path, w.Code)
		}
	}
	if len(hn.api.calls) > 0 && hn.api.calls[len(hn.api.calls)-1] != "ListNodes" {
		t.Fatalf("a write reached Headscale: %v", hn.api.calls)
	}
}

func TestNodeWritesAreAudited(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	do := func(method, path, body string) int {
		return hn.do(req{method: method, path: path, body: body, cookie: sess, csrf: csrf}).Code
	}
	if c := do("POST", "/api/v1/nodes/10/rename", `{"name":"alice-new"}`); c != 200 {
		t.Fatalf("rename: %d", c)
	}
	if c := do("PUT", "/api/v1/nodes/10/tags", `{"tags":["tag:server","tag:server"]}`); c != 200 {
		t.Fatalf("tags: %d", c)
	}
	if got := hn.api.nodes[10].Tags; len(got) != 1 {
		t.Fatalf("duplicate tags not removed: %v", got)
	}
	if c := do("PUT", "/api/v1/nodes/10/routes", `{"routes":["10.0.0.0/8","0.0.0.0/0"]}`); c != 200 {
		t.Fatalf("routes: %d", c)
	}
	if c := do("POST", "/api/v1/nodes/10/expire", ""); c != 200 {
		t.Fatalf("expire: %d", c)
	}
	if c := do("DELETE", "/api/v1/nodes/10", ""); c != http.StatusNoContent {
		t.Fatalf("delete: %d", c)
	}
	entries, _ := hn.st.ListAudit(t.Context(), store.AuditQuery{})
	var actions []string
	for _, e := range entries {
		actions = append(actions, e.Action+":"+e.Result)
	}
	want := "node.delete:ok node.expire:ok node.routes:ok node.tags:ok node.rename:ok auth.login:ok"
	if strings.Join(actions, " ") != want {
		t.Fatalf("audit trail:\n got %v\nwant %s", actions, want)
	}
	rename := entries[4]
	if rename.Target != "node:10:alice-laptop" || !strings.Contains(string(rename.Detail), `"after":"alice-new"`) {
		t.Fatalf("rename audit: %+v %s", rename, rename.Detail)
	}
}

func TestNodeWriteValidation(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	cases := []struct {
		method, path, body string
		code               int
		errCode            string
	}{
		{"POST", "/api/v1/nodes/10/rename", `{"name":"  "}`, 400, "invalid_name"},
		{"POST", "/api/v1/nodes/abc/rename", `{"name":"x"}`, 400, "bad_id"},
		{"PUT", "/api/v1/nodes/10/tags", `{"tags":["server"]}`, 400, "invalid_tag"},
		{"PUT", "/api/v1/nodes/10/tags", `{"tags":["tag:"]}`, 400, "invalid_tag"},
		{"PUT", "/api/v1/nodes/10/routes", `{"routes":["10.0.0.0/33"]}`, 400, "invalid_route"},
		{"POST", "/api/v1/nodes/10/rename", `{"name":"BAD NAME"}`, 400, "invalid"},
		{"POST", "/api/v1/nodes/999/expire", ``, 404, "not_found"},
	}
	for _, c := range cases {
		w := hn.do(req{method: c.method, path: c.path, body: c.body, cookie: sess, csrf: csrf})
		if w.Code != c.code || errCode(w) != c.errCode {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, w.Code, w.Body)
		}
	}
	// Headscale's own explanation reaches the admin.
	w := hn.do(req{method: "POST", path: "/api/v1/nodes/10/rename", body: `{"name":"BAD NAME"}`, cookie: sess, csrf: csrf})
	if !strings.Contains(w.Body.String(), "not a valid DNS label") {
		t.Fatalf("headscale message lost: %s", w.Body)
	}
	// Routes are normalised.
	hn.do(req{method: "PUT", path: "/api/v1/nodes/10/routes", body: `{"routes":["10.1.2.3/8"]}`, cookie: sess, csrf: csrf})
	if got := hn.api.nodes[10].ApprovedRoutes; len(got) != 1 || got[0] != "10.0.0.0/8" {
		t.Fatalf("route not normalised: %v", got)
	}
}

func TestRegisterNodeAcceptsPastedCommand(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	for _, in := range []string{
		"hskey-authreq-abc123",
		"https://hs.example.com/register/hskey-authreq-abc123",
		"headscale auth register --user alice --auth-id hskey-authreq-abc123",
	} {
		body, _ := json.Marshal(map[string]string{"user": "alice", "auth_id": in})
		hn.do(req{method: "POST", path: "/api/v1/nodes/register", body: string(body), cookie: sess, csrf: csrf})
		if got := hn.api.lastAuthID; got != "hskey-authreq-abc123" {
			t.Errorf("%q parsed as %q", in, hn.api.lastAuthID)
		}
	}
}

func TestUsers(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	w := hn.do(req{path: "/api/v1/users", cookie: sess})
	users := decode[struct{ Users []UserView }](t, w.Body.Bytes()).Users
	if len(users) != 2 || users[0].Name != "alice" || users[0].NodeCount != 1 || users[1].NodeCount != 0 {
		t.Fatalf("users: %+v", users)
	}
	if w := hn.do(req{method: "POST", path: "/api/v1/users", body: `{"name":"bob","email":"bob@example.com"}`, cookie: sess, csrf: csrf}); w.Code != http.StatusCreated {
		t.Fatalf("create: %d", w.Code)
	}
	if w := hn.do(req{method: "POST", path: "/api/v1/users", body: `{"name":"bob"}`, cookie: sess, csrf: csrf}); w.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d", w.Code)
	}
	if w := hn.do(req{method: "POST", path: "/api/v1/users/2/rename", body: `{"name":"renamed"}`, cookie: sess, csrf: csrf}); w.Code != 200 {
		t.Fatalf("rename: %d", w.Code)
	}

	// A user with nodes is protected: Headscale would cascade-delete them.
	w = hn.do(req{method: "DELETE", path: "/api/v1/users/1", cookie: sess, csrf: csrf})
	if w.Code != http.StatusConflict || errCode(w) != "user_has_nodes" || hn.api.called("DeleteUser") {
		t.Fatalf("user with nodes: %d %s", w.Code, w.Body)
	}
	if w := hn.do(req{method: "DELETE", path: "/api/v1/users/2", cookie: sess, csrf: csrf}); w.Code != http.StatusNoContent {
		t.Fatalf("delete empty user: %d", w.Code)
	}
	denied, _ := hn.st.ListAudit(t.Context(), store.AuditQuery{Action: "user.delete"})
	if len(denied) != 2 || denied[1].Result != store.ResultDenied || denied[0].Result != store.ResultOK {
		t.Fatalf("user.delete audit: %+v", denied)
	}
}

func TestPreAuthKeyShownOnceNeverAudited(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	w := hn.do(req{method: "POST", path: "/api/v1/preauthkeys", cookie: sess, csrf: csrf,
		body: `{"user_id":1,"reusable":true,"expires_in":"24h","tags":["tag:server"]}`})
	if w.Code != http.StatusCreated || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create: %d", w.Code)
	}
	resp := decode[struct {
		Secret   string
		Commands map[string]string
		Key      PreAuthKeyView
	}](t, w.Body.Bytes())
	if !strings.HasSuffix(resp.Secret, "SECRETVALUE") || !strings.Contains(resp.Commands["linux"], "--login-server=https://hs.example.com") {
		t.Fatalf("create response: %+v", resp)
	}
	if exp := resp.Key.Expiration; exp == nil || exp.Sub(hn.now).Hours() != 24 {
		t.Fatalf("expiry: %v", exp)
	}
	list := hn.do(req{path: "/api/v1/preauthkeys", cookie: sess})
	audit := hn.do(req{path: "/api/v1/audit", cookie: sess})
	for where, body := range map[string]string{"list": list.Body.String(), "audit": audit.Body.String(), "log": hn.logs.String()} {
		if strings.Contains(body, "SECRETVALUE") {
			t.Fatalf("pre-auth key secret leaked into %s", where)
		}
	}
	for _, bad := range []string{
		`{"user_id":1,"expires_in":"10s"}`,
		`{"user_id":1,"expires_in":"9000h"}`,
		`{"user_id":1,"expires_in":"soon"}`,
		`{"expires_in":"1h"}`,
	} {
		if w := hn.do(req{method: "POST", path: "/api/v1/preauthkeys", body: bad, cookie: sess, csrf: csrf}); w.Code != 400 {
			t.Errorf("%s accepted: %d", bad, w.Code)
		}
	}
}

func TestOwnAPIKeyProtected(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	keys := decode[struct{ Keys []APIKeyView }](t, hn.do(req{path: "/api/v1/apikeys", cookie: sess}).Body.Bytes()).Keys
	if len(keys) != 2 || !(keys[1].Current && keys[1].Prefix == "ownprefix123") || keys[0].Current {
		t.Fatalf("keys: %+v", keys)
	}
	for _, r := range []req{
		{method: "POST", path: "/api/v1/apikeys/ownprefix123/expire"},
		{method: "DELETE", path: "/api/v1/apikeys/ownprefix123"},
	} {
		r.cookie, r.csrf = sess, csrf
		if w := hn.do(r); w.Code != http.StatusConflict || errCode(w) != "own_api_key" {
			t.Fatalf("own key %s: %d", r.method, w.Code)
		}
	}
	if hn.api.called("ExpireApiKey:ownprefix123") || hn.api.called("DeleteApiKey:ownprefix123") { // gitleaks:allow (test fixture)
		t.Fatal("own key reached Headscale")
	}
	if w := hn.do(req{method: "POST", path: "/api/v1/apikeys/otherprefix1/expire", cookie: sess, csrf: csrf}); w.Code != http.StatusNoContent {
		t.Fatalf("other key: %d", w.Code)
	}
	// Without a known own prefix, nothing can be revoked.
	hn.srv.OwnAPIKeyPrefix = ""
	if w := hn.do(req{method: "DELETE", path: "/api/v1/apikeys/otherprefix1", cookie: sess, csrf: csrf}); w.Code != http.StatusConflict {
		t.Fatalf("unknown own prefix: %d", w.Code)
	}
}

func TestRoutesView(t *testing.T) {
	hn := newHarness(t)
	sess, _ := hn.login("viewer", "viewer-pass")
	routes := decode[struct{ Routes []RouteView }](t, hn.do(req{path: "/api/v1/routes", cookie: sess}).Body.Bytes()).Routes
	if len(routes) != 2 {
		t.Fatalf("routes: %+v", routes)
	}
	exit, lan := routes[0], routes[1]
	if !exit.ExitNode || exit.Approved || !exit.Advertised {
		t.Fatalf("exit route: %+v", exit)
	}
	if !lan.Approved || !lan.Serving || lan.ExitNode {
		t.Fatalf("lan route: %+v", lan)
	}
}

func TestNormalizeAPIKeyPrefix(t *testing.T) {
	if got := normalizeAPIKeyPrefix("hskey-api-Fake0Prefix1-***"); got != "Fake0Prefix1" { // gitleaks:allow (test fixture)
		t.Fatalf("display prefix: %q", got)
	}
	if got := normalizeAPIKeyPrefix("abcdefghijkl"); got != "abcdefghijkl" {
		t.Fatalf("bare prefix: %q", got)
	}
	// Legacy keys are listed as "<prefix>***", 7 to 10 characters that may
	// contain "-" and "_".
	for in, want := range map[string]string{"Ab3-x_9Kq2***": "Ab3-x_9Kq2", "abc-def***": "abc-def", "-abcdef***": "-abcdef"} {
		if got := normalizeAPIKeyPrefix(in); got != want {
			t.Fatalf("legacy %q: %q", in, got)
		}
	}
}

func TestLegacyAPIKeyCanBeDeleted(t *testing.T) {
	hn := newHarness(t)
	hn.api.apiKeys = append(hn.api.apiKeys, &v1.ApiKey{Id: 3, Prefix: "Ab3-x_9Kq2***"})
	sess, csrf := hn.login("admin", "admin-pass")
	keys := decode[struct{ Keys []APIKeyView }](t, hn.do(req{path: "/api/v1/apikeys", cookie: sess}).Body.Bytes())
	var legacy string
	for _, k := range keys.Keys {
		if k.ID == 3 {
			legacy = k.Prefix
		}
	}
	if legacy != "Ab3-x_9Kq2" {
		t.Fatalf("listed prefix: %q", legacy)
	}
	for _, a := range []struct{ method, path, call string }{
		{"POST", "/api/v1/apikeys/" + legacy + "/expire", "ExpireApiKey:Ab3-x_9Kq2"},
		{"DELETE", "/api/v1/apikeys/" + legacy, "DeleteApiKey:Ab3-x_9Kq2"},
		// The display form in the URL works too.
		{"DELETE", "/api/v1/apikeys/Ab3-x_9Kq2%2A%2A%2A", "DeleteApiKey:Ab3-x_9Kq2"},
	} {
		if w := hn.do(req{method: a.method, path: a.path, cookie: sess, csrf: csrf}); w.Code != http.StatusNoContent {
			t.Fatalf("%s %s: %d %s", a.method, a.path, w.Code, w.Body)
		}
		if got := hn.api.calls[len(hn.api.calls)-1]; got != a.call {
			t.Fatalf("%s %s: headscale got %q", a.method, a.path, got)
		}
	}
}

func TestAPIKeyPrefix(t *testing.T) {
	cases := map[string]string{
		"hskey-api-abcdefghijkl-secretpart": "abcdefghijkl", // gitleaks:allow (test fixture)
		"hskey-api-short-x":                 "",
		"legacy.key":                        "",
	}
	for in, want := range cases {
		if got := APIKeyPrefix(in); got != want {
			t.Errorf("APIKeyPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriteSurvivesClientDisconnect(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	ctx, cancel := context.WithCancel(context.Background())
	hn.api.duringExpire = cancel // the browser navigates away mid-request
	r := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/nodes/10/expire", nil)
	r.RemoteAddr = "192.0.2.10:1234"
	r.AddCookie(&http.Cookie{Name: "sess", Value: sess})
	r.Header.Set("X-CSRF-Token", csrf)
	hn.h.ServeHTTP(httptest.NewRecorder(), r)
	if !hn.api.called("ExpireNode") || hn.api.expireCtxErr != nil {
		t.Fatalf("write cancelled with the client: %v", hn.api.expireCtxErr)
	}
	got, _ := hn.st.ListAudit(context.Background(), store.AuditQuery{Action: "node.expire"})
	if len(got) != 1 || got[0].Result != store.ResultOK {
		t.Fatalf("write not audited: %+v", got)
	}
}
