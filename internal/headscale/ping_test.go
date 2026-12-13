package headscale

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParsePing(t *testing.T) {
	cases := []struct {
		file   string
		id     uint64
		status string
		err    bool
	}{
		{"ping-ok.html", 26, PingOK, false},
		{"ping-timeout.html", 25, PingTimeout, false},
		{"ping-notconn.html", 3, PingNotConnected, false},
		{"ping-notfound.html", 999, "", true},
		{"ping-ok.html", 25, "", true}, // the result is for another node
	}
	for _, c := range cases {
		got, err := parsePing(fixture(t, c.file), c.id)
		if (err != nil) != c.err || got.Status != c.status {
			t.Errorf("%s/%d: %+v %v", c.file, c.id, got, err)
		}
	}
	if got, _ := parsePing(fixture(t, "ping-ok.html"), 26); got.Latency != 542*time.Millisecond {
		t.Errorf("latency %s", got.Latency)
	}
	if _, err := parsePing(fixture(t, "ping-notfound.html"), 999); !IsPingNotFound(err) {
		t.Errorf("not found: %v", err)
	}
	if _, err := parsePing("<html><body>something else</body></html>", 1); err != ErrPingUnrecognised {
		t.Errorf("changed page: %v", err)
	}
}

func TestPinger(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/debug/ping" {
			http.NotFound(w, r)
			return
		}
		if r.FormValue("node") != "26" {
			http.Error(w, "debug access denied", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(fixture(t, "ping-ok.html")))
	}))
	defer srv.Close()
	p, err := NewPinger(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if r, err := p.Ping(context.Background(), 26); err != nil || r.Status != PingOK {
		t.Fatalf("ping: %+v %v", r, err)
	}
	if _, err := p.Ping(context.Background(), 7); err == nil {
		t.Fatal("HTTP 403 accepted")
	}
	for _, bad := range []string{"", "127.0.0.1:9090", "ftp://x"} {
		if _, err := NewPinger(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
