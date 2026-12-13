package server

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"

	"github.com/a1is3n/hs-panel/internal/poller"
	"github.com/a1is3n/hs-panel/internal/store"
)

// apiSource adapts the fake gRPC API to the poller.
type apiSource struct{ api *fakeAPI }

func (a apiSource) ListNodes(ctx context.Context) ([]*v1.Node, error) {
	r, err := a.api.ListNodes(ctx, &v1.ListNodesRequest{})
	return r.GetNodes(), err
}

func withPoller(hn *harness) *poller.Poller {
	p := &poller.Poller{Source: apiSource{hn.api}, Store: hn.st, Interval: 15 * time.Second,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return hn.now }}
	hn.srv.Feed = p
	return p
}

func (f *fakeAPI) listCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == "ListNodes" {
			n++
		}
	}
	return n
}

func TestNodeListServedFromSnapshot(t *testing.T) {
	hn := newHarness(t)
	p := withPoller(hn)
	p.PollOnce(context.Background())
	sess, csrf := hn.login("admin", "admin-pass")
	before := hn.api.listCalls()
	for range 3 {
		if w := hn.do(req{path: "/api/v1/nodes", cookie: sess}); w.Code != 200 || !strings.Contains(w.Body.String(), "alice-laptop") {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
	}
	if hn.api.listCalls() != before {
		t.Fatal("browsers' list requests reached Headscale despite a fresh snapshot")
	}
	// A write invalidates the snapshot: the next list asks Headscale.
	hn.do(req{method: "POST", path: "/api/v1/nodes/10/rename", body: `{"name":"renamed"}`, cookie: sess, csrf: csrf})
	w := hn.do(req{path: "/api/v1/nodes", cookie: sess})
	if hn.api.listCalls() != before+1 || !strings.Contains(w.Body.String(), `"renamed"`) {
		t.Fatalf("stale list after a write: %s", w.Body)
	}
}

func TestEventsEndpoint(t *testing.T) {
	hn := newHarness(t)
	p := withPoller(hn)
	ctx := context.Background()
	p.PollOnce(ctx)
	hn.api.setOnline(10, false)
	hn.now = hn.now.Add(15 * time.Second)
	p.PollOnce(ctx)

	sess, _ := hn.login("viewer", "viewer-pass")
	w := hn.do(req{path: "/api/v1/events?node=10&type=offline,online", cookie: sess})
	evs := decode[struct{ Events []store.NodeEvent }](t, w.Body.Bytes()).Events
	if w.Code != 200 || len(evs) != 1 || evs[0].Type != "offline" || evs[0].NodeName != "alice-laptop" || evs[0].User != "alice" {
		t.Fatalf("events: %d %+v", w.Code, evs)
	}
	for _, bad := range []string{"?type=bogus", "?node=x", "?before=x", "?limit=x"} {
		if w := hn.do(req{path: "/api/v1/events" + bad, cookie: sess}); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
}

// sseReader reads server-sent events.
type sseReader struct{ r *bufio.Reader }

func (s sseReader) next(t *testing.T) (string, string) {
	t.Helper()
	var event, data string
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			t.Fatalf("stream ended: %v (event %q)", err, event)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "" && event != "":
			return event, data
		case strings.HasPrefix(line, "event: "):
			event = line[7:]
		case strings.HasPrefix(line, "data: "):
			data = line[6:]
		}
	}
}

func TestStream(t *testing.T) {
	old := streamInterval
	streamInterval = 50 * time.Millisecond
	defer func() { streamInterval = old }()

	hn := newHarness(t)
	p := withPoller(hn)
	ctx := context.Background()
	p.PollOnce(ctx)
	sess, csrf := hn.login("viewer", "viewer-pass")

	// Short server timeouts, as in production (but scaled down): the stream must outlive them.
	ts := httptest.NewUnstartedServer(hn.h)
	ts.Config.ReadTimeout = 200 * time.Millisecond
	ts.Config.WriteTimeout = 200 * time.Millisecond
	ts.Start()
	defer ts.Close()
	r, _ := http.NewRequest("GET", ts.URL+"/api/v1/events/stream", nil)
	r.AddCookie(&http.Cookie{Name: "sess", Value: sess})
	res, err := ts.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || ct != "text/event-stream" {
		t.Fatalf("stream: %d %s", res.StatusCode, ct)
	}
	sse := sseReader{bufio.NewReader(res.Body)}

	if ev, data := sse.next(t); ev != "nodes" || !strings.Contains(data, "alice-laptop") {
		t.Fatalf("first message: %s %s", ev, data)
	}
	time.Sleep(500 * time.Millisecond) // past both timeouts
	hn.api.setOnline(10, false)
	p.PollOnce(ctx)
	if ev, data := sse.next(t); ev != "nodes" || !strings.Contains(data, `"online":false`) {
		t.Fatalf("update: %s %s", ev, data)
	}
	if ev, data := sse.next(t); ev != "events" || !strings.Contains(data, `"type":"offline"`) {
		t.Fatalf("events: %s %s", ev, data)
	}

	// Logging out ends the stream.
	hn.do(req{method: "POST", path: "/api/v1/auth/logout", cookie: sess, csrf: csrf})
	if ev, _ := sse.next(t); ev != "session_ended" {
		t.Fatalf("after logout: %s", ev)
	}
}

func TestStreamNeedsSession(t *testing.T) {
	hn := newHarness(t)
	withPoller(hn)
	if w := hn.do(req{path: "/api/v1/events/stream"}); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous stream: %d", w.Code)
	}
}
