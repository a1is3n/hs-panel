package poller

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"

	"github.com/a1is3n/hs-panel/internal/hsdb"
	"github.com/a1is3n/hs-panel/internal/store"
)

type fakeSource struct {
	mu    sync.Mutex
	nodes []*v1.Node
	err   error
	calls int
}

func (f *fakeSource) ListNodes(context.Context) ([]*v1.Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.nodes, f.err
}

func (f *fakeSource) set(nodes ...*v1.Node) {
	f.mu.Lock()
	f.nodes = nodes
	f.mu.Unlock()
}

type fakeExtras struct {
	m   map[uint64]hsdb.NodeExtra
	err error
}

func (f *fakeExtras) NodeExtras(context.Context) (map[uint64]hsdb.NodeExtra, error) {
	return f.m, f.err
}

func node(id uint64, name string, online bool) *v1.Node {
	return &v1.Node{Id: id, GivenName: name, Online: online, User: &v1.User{Name: "u"}}
}

func setup(t *testing.T) (*Poller, *fakeSource, *fakeExtras, *store.Store, *time.Time) {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(1_800_000_000, 0)
	src := &fakeSource{}
	ex := &fakeExtras{m: map[uint64]hsdb.NodeExtra{}}
	p := &Poller{Source: src, Extras: ex, Store: st, Interval: 15 * time.Second, Retention: 24 * time.Hour,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }}
	return p, src, ex, st, &now
}

func types(evs []store.NodeEvent) []string {
	out := []string{}
	for _, e := range evs {
		out = append(out, e.Type+":"+e.NodeName)
	}
	return out
}

func TestEvents(t *testing.T) {
	p, src, ex, st, now := setup(t)
	ctx := context.Background()
	sub, cancel := p.Subscribe()
	defer cancel()

	src.set(node(1, "a", true), node(2, "b", false))
	ex.m[1] = hsdb.NodeExtra{Endpoints: []string{"192.0.2.1:41641"}, ClientVersion: "1.90.0", OS: "windows"}
	p.PollOnce(ctx)
	if s := <-sub; len(s.Events) != 0 || len(s.Nodes) != 2 {
		t.Fatalf("first poll must only record state: %v", types(s.Events))
	}

	*now = now.Add(15 * time.Second)
	src.set(node(1, "a2", false), node(3, "c", true))
	ex.m[1] = hsdb.NodeExtra{Endpoints: []string{"198.51.100.9:41641"}, ClientVersion: "1.92.0", OS: "windows"}
	p.PollOnce(ctx)
	s := <-sub
	got := types(s.Events)
	want := []string{"renamed:a2", "offline:a2", "endpoints:a2", "client_version:a2", "added:c", "online:c", "removed:b"}
	if len(got) != len(want) {
		t.Fatalf("events:\n got %v\nwant %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events:\n got %v\nwant %v", got, want)
		}
	}
	stored, _ := st.ListNodeEvents(ctx, store.EventQuery{})
	if len(stored) != 7 || stored[len(stored)-1].Old != "a" || !stored[0].At.Equal(*now) {
		t.Fatalf("stored: %+v", stored)
	}
	ep, _ := st.ListNodeEvents(ctx, store.EventQuery{Types: []string{EventEndpoints}})
	if ep[0].Old != `["192.0.2.1:41641"]` || ep[0].New != `["198.51.100.9:41641"]` {
		t.Fatalf("endpoints event: %+v", ep[0])
	}
}

func TestDatabaseOutageIsNotAChange(t *testing.T) {
	p, src, ex, st, _ := setup(t)
	ctx := context.Background()
	src.set(node(1, "a", true))
	ex.m[1] = hsdb.NodeExtra{Endpoints: []string{"192.0.2.1:1"}, ClientVersion: "1.0"}
	p.PollOnce(ctx)
	ex.err = errors.New("db gone")
	p.PollOnce(ctx)
	ex.err = nil
	p.PollOnce(ctx)
	if evs, _ := st.ListNodeEvents(ctx, store.EventQuery{}); len(evs) != 0 {
		t.Fatalf("bogus events: %v", types(evs))
	}
}

func TestStateSurvivesRestart(t *testing.T) {
	p, src, _, st, now := setup(t)
	ctx := context.Background()
	src.set(node(1, "a", true))
	p.PollOnce(ctx)

	// A new poller (panel restart) compares with the saved state.
	p2 := &Poller{Source: src, Store: st, Interval: p.Interval, Log: p.Log, Now: p.Now}
	src.set(node(1, "a", false))
	*now = now.Add(time.Minute)
	p2.PollOnce(ctx)
	if evs, _ := st.ListNodeEvents(ctx, store.EventQuery{}); len(evs) != 1 || evs[0].Type != EventOffline {
		t.Fatalf("after restart: %v", types(evs))
	}
}

func TestLatestFreshnessAndErrors(t *testing.T) {
	p, src, _, _, now := setup(t)
	ctx := context.Background()
	if _, ok := p.Latest(); ok {
		t.Fatal("fresh before any poll")
	}
	src.set(node(1, "a", true))
	p.PollOnce(ctx)
	if s, ok := p.Latest(); !ok || len(s.Nodes) != 1 {
		t.Fatal("not fresh after poll")
	}
	p.Kick()
	if _, ok := p.Latest(); ok {
		t.Fatal("fresh after Kick")
	}
	p.PollOnce(ctx)
	*now = now.Add(31 * time.Second)
	if _, ok := p.Latest(); ok {
		t.Fatal("fresh after two intervals")
	}
	src.err = errors.New("unavailable")
	sub, cancel := p.Subscribe()
	defer cancel()
	<-sub // initial
	p.PollOnce(ctx)
	if s := <-sub; s.Err == nil {
		t.Fatal("error not published")
	}
	if _, ok := p.Latest(); ok {
		t.Fatal("fresh while Headscale is down")
	}
}

// kickSource calls Kick in the middle of ListNodes, like a write that lands
// while a poll is in flight.
type kickSource struct {
	fakeSource
	p *Poller
}

func (k *kickSource) ListNodes(ctx context.Context) ([]*v1.Node, error) {
	k.p.Kick()
	return k.fakeSource.ListNodes(ctx)
}

func TestKickDuringPollKeepsSnapshotStale(t *testing.T) {
	p, src, _, _, _ := setup(t)
	ks := &kickSource{p: p}
	ks.set(src.nodes...)
	p.Source = ks
	p.PollOnce(context.Background())
	if _, ok := p.Latest(); ok {
		t.Fatal("a snapshot read before a write counts as fresh")
	}
}

func TestSlowSubscriberKeepsEvents(t *testing.T) {
	p, src, _, _, _ := setup(t)
	ctx := context.Background()
	src.set(node(1, "a", true))
	p.PollOnce(ctx)
	sub, cancel := p.Subscribe()
	defer cancel()
	// Two polls without reading: the subscriber gets one snapshot with both events.
	src.set(node(1, "a", false))
	p.PollOnce(ctx)
	src.set(node(1, "a", true))
	p.PollOnce(ctx)
	s := <-sub
	if got := types(s.Events); len(got) != 2 || got[0] != "offline:a" || got[1] != "online:a" {
		t.Fatalf("merged events: %v", got)
	}
}
