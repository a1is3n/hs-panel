package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/a1is3n/hs-panel/internal/headscale"
)

type fakeHS struct{ h headscale.Health }

func (f fakeHS) Health(context.Context) headscale.Health { return f.h }

type fakeDB struct {
	n   int
	err error
}

func (f fakeDB) NodeCount(context.Context) (int, error) { return f.n, f.err }

func get(t *testing.T, h http.Handler, p string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
	return w
}

func TestHealthOK(t *testing.T) {
	s := &Server{Version: "test", Headscale: fakeHS{headscale.Health{GRPCOK: true, DatabaseOK: true, Version: "v0.29.8"}}, DB: fakeDB{n: 5}}
	w := get(t, s.Handler(), "/api/v1/health")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var rep HealthReport
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.OK || rep.DB == nil || rep.DB.Nodes != 5 || rep.Headscale.Version != "v0.29.8" {
		t.Fatalf("unexpected report: %+v", rep)
	}
}

func TestHealthDegraded(t *testing.T) {
	cases := map[string]*Server{
		"grpc down": {Headscale: fakeHS{headscale.Health{Error: "grpc: down"}}},
		"db error":  {Headscale: fakeHS{headscale.Health{GRPCOK: true, DatabaseOK: true}}, DB: fakeDB{err: errors.New("locked")}},
	}
	for name, s := range cases {
		if w := get(t, s.Handler(), "/api/v1/health"); w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d", name, w.Code)
		}
	}
}

func TestSPAFallbackAndAssets(t *testing.T) {
	ui := fstest.MapFS{
		"index.html":               {Data: []byte("<html>app</html>")},
		"_app/immutable/app.12.js": {Data: []byte("js")},
	}
	h := (&Server{Headscale: fakeHS{}, UI: ui}).Handler()

	if w := get(t, h, "/nodes/42"); w.Code != 200 || !strings.Contains(w.Body.String(), "app") {
		t.Fatalf("client route not served index.html: %d", w.Code)
	}
	w := get(t, h, "/_app/immutable/app.12.js")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := get(t, h, "/missing.js"); w.Code != http.StatusNotFound {
		t.Fatalf("missing asset: %d", w.Code)
	}
	if w := get(t, h, "/api/v1/nope"); w.Code != http.StatusNotFound || !strings.Contains(w.Header().Get("Content-Type"), "json") {
		t.Fatalf("unknown API route: %d", w.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	w := get(t, (&Server{Headscale: fakeHS{}}).Handler(), "/healthz")
	if w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("security headers missing")
	}
}
