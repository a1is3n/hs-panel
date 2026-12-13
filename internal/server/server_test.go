package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/a1is3n/hs-panel/internal/auth"
	"github.com/a1is3n/hs-panel/internal/headscale"
	"github.com/a1is3n/hs-panel/internal/store"
)

type fakeHS struct{ h headscale.Health }

func (f fakeHS) Health(context.Context) headscale.Health { return f.h }

type fakeDB struct {
	n   int
	err error
}

func (f fakeDB) NodeCount(context.Context) (int, error) { return f.n, f.err }

// fakeProvider knows fixed users; "outage" simulates an unreachable directory.
type fakeProvider struct {
	mu    sync.Mutex
	calls int
	down  bool
}

var fakeUsers = map[string]struct {
	pw     string
	groups []string
}{
	"admin":  {"admin-pass", []string{"admins"}},
	"viewer": {"viewer-pass", []string{"viewers"}},
	"nobody": {"nobody-pass", []string{"others"}},
}

func (p *fakeProvider) Name() string { return "fake" }

func (p *fakeProvider) Authenticate(_ context.Context, u, pw string) (*auth.Identity, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.down {
		return nil, fmt.Errorf("%w: dial tcp: connection refused", auth.ErrUnavailable)
	}
	if err := auth.ValidateInput(u, pw); err != nil {
		return nil, err
	}
	fu, ok := fakeUsers[u]
	if !ok || fu.pw != pw {
		return nil, auth.ErrInvalidCredentials
	}
	return &auth.Identity{Username: u, DisplayName: strings.ToUpper(u), Groups: fu.groups}, nil
}

type harness struct {
	t    *testing.T
	srv  *Server
	h    http.Handler
	prov *fakeProvider
	st   *store.Store
	logs *bytes.Buffer
	now  time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	hn := &harness{t: t, prov: &fakeProvider{}, st: st, logs: &bytes.Buffer{}, now: time.Unix(1_800_000_000, 0)}
	hn.srv = &Server{
		Version:   "test",
		Headscale: fakeHS{headscale.Health{GRPCOK: true, DatabaseOK: true, Version: "v0.29.8"}},
		DB:        fakeDB{n: 5},
		Log:       slog.New(slog.NewTextHandler(hn.logs, nil)),
		Store:     st,
		Auth: AuthConfig{
			Provider: hn.prov, Roles: auth.RoleMap{Admin: []string{"admins"}, Viewer: []string{"viewers"}},
			Limiter: auth.NewLimiter(3, 15*time.Minute).WithClock(func() time.Time { return hn.now }), IdleTimeout: time.Hour, MaxLifetime: 8 * time.Hour,
			CookieName: "sess", CookieSecure: true,
		},
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		Now:            func() time.Time { return hn.now },
	}
	hn.h = hn.srv.Handler()
	return hn
}

type req struct {
	method, path, body string
	cookie, csrf       string
	headers            map[string]string
}

func (hn *harness) do(r req) *httptest.ResponseRecorder {
	hn.t.Helper()
	if r.method == "" {
		r.method = http.MethodGet
	}
	hr := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	hr.RemoteAddr = "192.0.2.10:5555"
	if r.body != "" {
		hr.Header.Set("Content-Type", "application/json")
	}
	if r.cookie != "" {
		hr.AddCookie(&http.Cookie{Name: "sess", Value: r.cookie})
	}
	if r.csrf != "" {
		hr.Header.Set("X-CSRF-Token", r.csrf)
	}
	for k, v := range r.headers {
		hr.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	hn.h.ServeHTTP(w, hr)
	return w
}

func loginBody(u, p string) string {
	b, _ := json.Marshal(map[string]string{"username": u, "password": p})
	return string(b)
}

// login returns the session cookie and CSRF token.
func (hn *harness) login(u, p string) (string, string) {
	hn.t.Helper()
	w := hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody(u, p)})
	if w.Code != http.StatusOK {
		hn.t.Fatalf("login %s: %d %s", u, w.Code, w.Body)
	}
	var info SessionInfo
	_ = json.Unmarshal(w.Body.Bytes(), &info)
	for _, c := range w.Result().Cookies() {
		if c.Name == "sess" {
			return c.Value, info.CSRFToken
		}
	}
	hn.t.Fatal("no session cookie")
	return "", ""
}

func errCode(w *httptest.ResponseRecorder) string {
	var e struct{ Error string }
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return e.Error
}

func TestPublicAndProtectedRoutes(t *testing.T) {
	hn := newHarness(t)
	if w := hn.do(req{path: "/healthz"}); w.Code != 200 {
		t.Fatalf("/healthz: %d", w.Code)
	}
	for _, p := range []string{"/api/v1/health", "/api/v1/auth/me", "/api/v1/audit"} {
		if w := hn.do(req{path: p}); w.Code != http.StatusUnauthorized || errCode(w) != "unauthenticated" {
			t.Errorf("%s without session: %d", p, w.Code)
		}
	}
}

func TestLoginSuccessCookieAndMe(t *testing.T) {
	hn := newHarness(t)
	w := hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "admin-pass")})
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || len(c.Value) < 40 {
		t.Fatalf("cookie flags: %+v", c)
	}
	var info SessionInfo
	_ = json.Unmarshal(w.Body.Bytes(), &info)
	if info.User.Role != auth.RoleAdmin || info.User.DisplayName != "ADMIN" || info.CSRFToken == "" {
		t.Fatalf("login body: %+v", info)
	}
	if strings.Contains(w.Body.String(), c.Value) {
		t.Fatal("session token leaked into the response body")
	}

	me := hn.do(req{path: "/api/v1/auth/me", cookie: c.Value})
	if me.Code != 200 || !strings.Contains(me.Body.String(), `"role":"admin"`) {
		t.Fatalf("me: %d %s", me.Code, me.Body)
	}
	if h := hn.do(req{path: "/api/v1/health", cookie: c.Value}); h.Code != 200 {
		t.Fatalf("health with session: %d", h.Code)
	}
}

func TestLoginFailuresAndRateLimit(t *testing.T) {
	hn := newHarness(t)
	for i := 0; i < 3; i++ {
		w := hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "wrong")})
		if w.Code != http.StatusUnauthorized || errCode(w) != "invalid_credentials" {
			t.Fatalf("attempt %d: %d %s", i, w.Code, w.Body)
		}
	}
	calls := hn.prov.calls
	// Fourth attempt, even with the right password, is throttled before the provider.
	w := hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "admin-pass")})
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("not throttled: %d", w.Code)
	}
	if hn.prov.calls != calls {
		t.Fatal("throttled attempt reached the identity provider")
	}
	// Unknown users get the same answer as wrong passwords.
	hn2 := newHarness(t)
	if w := hn2.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("ghost", "x")}); errCode(w) != "invalid_credentials" {
		t.Fatalf("unknown user: %s", w.Body)
	}
	// After the window, login works again.
	hn.now = hn.now.Add(16 * time.Minute)
	hn.login("admin", "admin-pass")
}

func TestLoginNoRoleAndOutage(t *testing.T) {
	hn := newHarness(t)
	if w := hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("nobody", "nobody-pass")}); w.Code != http.StatusForbidden || errCode(w) != "no_role" {
		t.Fatalf("no role: %d %s", w.Code, w.Body)
	}
	hn.prov.down = true
	for i := 0; i < 5; i++ {
		w := hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "admin-pass")})
		if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "connection refused") {
			t.Fatalf("outage: %d %s (internal details must not reach the client)", w.Code, w.Body)
		}
	}
	// Outages are not counted as failures.
	hn.prov.down = false
	hn.login("admin", "admin-pass")
}

func TestLoginRejectsBadRequests(t *testing.T) {
	hn := newHarness(t)
	cases := []struct {
		r    req
		code int
	}{
		{req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "admin-pass"), headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}}, http.StatusUnsupportedMediaType},
		{req{method: "POST", path: "/api/v1/auth/login", body: `{"username":"admin","password":"admin-pass","extra":1}`}, http.StatusBadRequest},
		{req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "admin-pass"), headers: map[string]string{"Origin": "https://evil.example"}}, http.StatusForbidden},
		{req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "admin-pass"), headers: map[string]string{"Sec-Fetch-Site": "cross-site"}}, http.StatusForbidden},
		{req{method: "GET", path: "/api/v1/auth/login"}, http.StatusMethodNotAllowed},
	}
	for i, c := range cases {
		if got := hn.do(c.r).Code; got != c.code {
			t.Errorf("case %d: %d, want %d", i, got, c.code)
		}
	}
	// Same-origin Origin header is fine.
	ok := hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "admin-pass"), headers: map[string]string{"Origin": "http://example.com"}})
	if ok.Code != 200 {
		t.Fatalf("same-origin login refused: %d", ok.Code)
	}
}

func TestLogoutNeedsCSRFAndEndsSession(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("viewer", "viewer-pass")
	if w := hn.do(req{method: "POST", path: "/api/v1/auth/logout", cookie: sess}); w.Code != http.StatusForbidden || errCode(w) != "csrf" {
		t.Fatalf("logout without CSRF: %d", w.Code)
	}
	if w := hn.do(req{method: "POST", path: "/api/v1/auth/logout", cookie: sess, csrf: "wrong"}); w.Code != http.StatusForbidden {
		t.Fatalf("logout with wrong CSRF: %d", w.Code)
	}
	if w := hn.do(req{method: "POST", path: "/api/v1/auth/logout", cookie: sess, csrf: csrf}); w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", w.Code)
	}
	if w := hn.do(req{path: "/api/v1/auth/me", cookie: sess}); w.Code != http.StatusUnauthorized {
		t.Fatalf("session alive after logout: %d", w.Code)
	}
}

func TestSessionTimeouts(t *testing.T) {
	hn := newHarness(t)
	sess, _ := hn.login("viewer", "viewer-pass")
	hn.now = hn.now.Add(61 * time.Minute) // idle timeout is 1h
	if w := hn.do(req{path: "/api/v1/auth/me", cookie: sess}); w.Code != http.StatusUnauthorized {
		t.Fatalf("idle session accepted: %d", w.Code)
	}
}

func TestLoginReplacesOldSession(t *testing.T) {
	hn := newHarness(t)
	old, _ := hn.login("viewer", "viewer-pass")
	w := hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "admin-pass"), cookie: old})
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if hn.do(req{path: "/api/v1/auth/me", cookie: old}).Code != http.StatusUnauthorized {
		t.Fatal("old session survived a new login")
	}
}

func TestAuditEndpointAndContent(t *testing.T) {
	hn := newHarness(t)
	hn.do(req{method: "POST", path: "/api/v1/auth/login", body: loginBody("admin", "Sup3r-Secret-Typo")})
	viewer, _ := hn.login("viewer", "viewer-pass")
	if w := hn.do(req{path: "/api/v1/audit", cookie: viewer}); w.Code != http.StatusForbidden {
		t.Fatalf("viewer read audit: %d", w.Code)
	}
	admin, _ := hn.login("admin", "admin-pass")
	w := hn.do(req{path: "/api/v1/audit?action=auth.login", cookie: admin})
	if w.Code != 200 {
		t.Fatalf("audit: %d", w.Code)
	}
	var body struct{ Entries []store.AuditEntry }
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if len(body.Entries) != 3 || body.Entries[2].Result != store.ResultFailed || body.Entries[0].Actor != "admin" || body.Entries[0].IP != "192.0.2.10" {
		t.Fatalf("audit entries: %+v", body.Entries)
	}
	for _, secret := range []string{"Sup3r-Secret-Typo", "admin-pass", "viewer-pass", viewer, admin} {
		if strings.Contains(w.Body.String(), secret) || strings.Contains(hn.logs.String(), secret) {
			t.Fatalf("secret %q found in audit log or server log", secret[:4]+"…")
		}
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		remote, xff, want string
	}{
		{"192.0.2.1:1", "203.0.113.7", "192.0.2.1"},            // untrusted peer: header ignored
		{"10.0.0.5:1", "203.0.113.7", "203.0.113.7"},           // trusted proxy
		{"10.0.0.5:1", "6.6.6.6, 203.0.113.7", "203.0.113.7"},  // spoofed left part ignored
		{"10.0.0.5:1", "203.0.113.7, 10.0.0.9", "203.0.113.7"}, // proxy chain
		{"10.0.0.5:1", "", "10.0.0.5"},                         // no header
		{"10.0.0.5:1", "garbage", "10.0.0.5"},                  // unparsable
		{"[::ffff:10.0.0.5]:1", "203.0.113.7", "203.0.113.7"},  // IPv4-mapped peer
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := clientIP(r, trusted); got != c.want {
			t.Errorf("remote=%s xff=%q: got %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}

func TestHealthDegraded(t *testing.T) {
	hn := newHarness(t)
	sess, _ := hn.login("viewer", "viewer-pass")
	hn.srv.DB = fakeDB{err: errors.New("locked")}
	if w := hn.do(req{path: "/api/v1/health", cookie: sess}); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("degraded health: %d", w.Code)
	}
}

func TestSPAFallbackAndAssets(t *testing.T) {
	hn := newHarness(t)
	hn.srv.UI = fstest.MapFS{
		"index.html":               {Data: []byte("<html>app</html>")},
		"_app/immutable/app.12.js": {Data: []byte("js")},
	}
	hn.h = hn.srv.Handler()
	if w := hn.do(req{path: "/nodes/42"}); w.Code != 200 || !strings.Contains(w.Body.String(), "app") {
		t.Fatalf("client route not served index.html: %d", w.Code)
	}
	w := hn.do(req{path: "/_app/immutable/app.12.js"})
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := hn.do(req{path: "/missing.js"}); w.Code != http.StatusNotFound {
		t.Fatalf("missing asset: %d", w.Code)
	}
	if w := hn.do(req{path: "/api/v1/nope"}); w.Code != http.StatusNotFound {
		t.Fatalf("unknown API route: %d", w.Code)
	}
	if w := hn.do(req{path: "/healthz"}); w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("security headers missing")
	}
}
