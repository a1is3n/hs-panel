package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/a1is3n/hs-panel/internal/headscale"
	"github.com/a1is3n/hs-panel/internal/store"
)

type fakePinger struct {
	res     headscale.PingResult
	err     error
	block   chan struct{} // when set, Ping waits for it
	started chan struct{}
	once    sync.Once
}

func (f *fakePinger) Ping(ctx context.Context, id uint64) (headscale.PingResult, error) {
	if f.block != nil {
		f.once.Do(func() { close(f.started) })
		<-f.block
	}
	return f.res, f.err
}

func TestPingNode(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("viewer", "viewer-pass")
	ping := func() (int, string, pingResponse) {
		w := hn.do(req{method: "POST", path: "/api/v1/nodes/10/ping", cookie: sess, csrf: csrf})
		var out pingResponse
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, errCode(w), out
	}

	// Not configured: the feature is off and the endpoint says so.
	if code, e, _ := ping(); code != 404 || e != "ping_unavailable" {
		t.Fatalf("unconfigured: %d %s", code, e)
	}
	w := hn.do(req{path: "/api/v1/auth/me", cookie: sess})
	if info := decode[SessionInfo](t, w.Body.Bytes()); info.Features.Ping {
		t.Fatal("ping advertised without a pinger")
	}

	fp := &fakePinger{res: headscale.PingResult{Status: headscale.PingOK, Latency: 540 * time.Millisecond}}
	hn.srv.Pinger = fp
	w = hn.do(req{path: "/api/v1/auth/me", cookie: sess})
	if info := decode[SessionInfo](t, w.Body.Bytes()); !info.Features.Ping {
		t.Fatal("ping not advertised")
	}
	if code, _, out := ping(); code != 200 || out.Status != "ok" || out.LatencyMS != 540 {
		t.Fatalf("ok: %d %+v", code, out)
	}
	fp.res = headscale.PingResult{Status: headscale.PingTimeout}
	if code, _, out := ping(); code != 200 || out.Status != "timeout" || out.LatencyMS != 0 {
		t.Fatalf("timeout: %d %+v", code, out)
	}
	fp.res, fp.err = headscale.PingResult{}, headscale.ErrPingUnrecognised
	if code, e, _ := ping(); code != 502 || e != "ping_unrecognised" {
		t.Fatalf("unrecognised: %d %s", code, e)
	}
	fp.err = errors.New("connection refused")
	if code, e, _ := ping(); code != 502 || e != "ping_failed" {
		t.Fatalf("failed: %d %s", code, e)
	}
	if w := hn.do(req{method: "POST", path: "/api/v1/nodes/999/ping", cookie: sess, csrf: csrf}); w.Code != 404 {
		t.Fatalf("unknown node: %d", w.Code)
	}
	// CSRF is required like for any POST.
	if w := hn.do(req{method: "POST", path: "/api/v1/nodes/10/ping", cookie: sess}); w.Code != 403 {
		t.Fatalf("without CSRF: %d", w.Code)
	}

	entries, _ := hn.st.ListAudit(t.Context(), store.AuditQuery{Action: "node.ping"})
	if len(entries) != 4 || entries[0].Actor != "viewer" || entries[3].Result != store.ResultOK {
		t.Fatalf("audit: %+v", entries)
	}
}

func TestPingDoesNotKickPoller(t *testing.T) {
	hn := newHarness(t)
	p := withPoller(hn)
	p.PollOnce(context.Background())
	hn.srv.Pinger = &fakePinger{res: headscale.PingResult{Status: headscale.PingOK, Latency: time.Millisecond}}
	sess, csrf := hn.login("viewer", "viewer-pass")
	hn.do(req{method: "POST", path: "/api/v1/nodes/10/ping", cookie: sess, csrf: csrf})
	if _, ok := p.Latest(); !ok {
		t.Fatal("a ping invalidated the node snapshot")
	}
}

func TestPingLimits(t *testing.T) {
	hn := newHarness(t)
	fp := &fakePinger{res: headscale.PingResult{Status: headscale.PingOK, Latency: time.Millisecond},
		block: make(chan struct{}), started: make(chan struct{})}
	hn.srv.Pinger = fp
	sess, csrf := hn.login("viewer", "viewer-pass")
	done := make(chan int)
	go func() {
		done <- hn.do(req{method: "POST", path: "/api/v1/nodes/10/ping", cookie: sess, csrf: csrf}).Code
	}()
	<-fp.started
	// The same node again while its ping runs: refused.
	if w := hn.do(req{method: "POST", path: "/api/v1/nodes/10/ping", cookie: sess, csrf: csrf}); w.Code != 429 || errCode(w) != "ping_busy" {
		t.Fatalf("second ping: %d %s", w.Code, errCode(w))
	}
	close(fp.block)
	if code := <-done; code != 200 {
		t.Fatalf("first ping: %d", code)
	}

	var l pingLimiter
	for i := range uint64(maxPings) {
		if !l.acquire(i) {
			t.Fatalf("slot %d refused", i)
		}
	}
	if l.acquire(99) {
		t.Fatal("more than maxPings at once")
	}
	l.release(0)
	if !l.acquire(99) {
		t.Fatal("slot not freed")
	}
}
