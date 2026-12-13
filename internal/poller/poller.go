// Package poller reads Headscale's node list on a fixed interval, records
// changes as node events and pushes each snapshot to subscribers (the
// browsers' event streams). One poller serves every browser, so the number of
// open tabs does not multiply the load on Headscale.
package poller

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"

	"github.com/a1is3n/hs-panel/internal/hsdb"
	"github.com/a1is3n/hs-panel/internal/store"
)

// Event types.
const (
	EventAdded         = "added"
	EventRemoved       = "removed"
	EventOnline        = "online"
	EventOffline       = "offline"
	EventRenamed       = "renamed"
	EventEndpoints     = "endpoints"
	EventClientVersion = "client_version"
	EventOS            = "os"
)

// Source lists Headscale's nodes.
type Source interface {
	ListNodes(ctx context.Context) ([]*v1.Node, error)
}

// Extras reads node details from the read-only database (optional).
type Extras interface {
	NodeExtras(ctx context.Context) (map[uint64]hsdb.NodeExtra, error)
}

// Store keeps events and the last seen state.
type Store interface {
	AddNodeEvents(ctx context.Context, evs []store.NodeEvent) error
	NodeStates(ctx context.Context) (map[uint64]string, error)
	SaveNodeStates(ctx context.Context, states map[uint64]string, now time.Time) error
	PurgeNodeEvents(ctx context.Context, before time.Time) (int64, error)
}

// Snapshot is the result of one poll.
type Snapshot struct {
	At     time.Time
	Nodes  []*v1.Node
	Extras map[uint64]hsdb.NodeExtra // nil without a database
	Events []store.NodeEvent         // new in this poll
	Err    error                     // set when Headscale could not be read
}

// Poller polls Headscale. Configure the fields, then call Run.
type Poller struct {
	Source    Source
	Extras    Extras // may be nil
	Store     Store
	Interval  time.Duration
	Retention time.Duration // 0 keeps events forever
	Log       *slog.Logger
	Now       func() time.Time

	mu        sync.Mutex
	last      Snapshot
	have      bool
	gen       uint64 // bumped by Kick
	freshGen  uint64 // gen at the start of the poll that produced last
	state     map[uint64]nodeState
	loaded    bool
	subs      map[chan Snapshot]struct{}
	kick      chan struct{}
	lastPurge time.Time
	lastErr   string
}

// nodeState is what the poller remembers about a node between polls.
type nodeState struct {
	Name          string   `json:"name"`
	User          string   `json:"user"`
	Online        bool     `json:"online"`
	Endpoints     []string `json:"endpoints,omitempty"`
	ClientVersion string   `json:"client_version,omitempty"`
	OS            string   `json:"os,omitempty"`
	HasExtra      bool     `json:"has_extra,omitempty"`
}

func (p *Poller) init() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.subs == nil {
		p.subs = map[chan Snapshot]struct{}{}
		p.kick = make(chan struct{}, 1)
	}
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Log == nil {
		p.Log = slog.Default()
	}
}

// Run polls until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	p.init()
	t := time.NewTicker(p.Interval)
	defer t.Stop()
	for {
		p.PollOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-p.kick:
		}
	}
}

// Kick asks for a poll now, e.g. after a change made through the panel.
// Until it has run, Latest reports no fresh snapshot.
func (p *Poller) Kick() {
	p.init()
	p.mu.Lock()
	p.gen++
	p.mu.Unlock()
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// Latest returns the last successful snapshot if it is fresh: younger than
// two intervals and not invalidated by Kick.
func (p *Poller) Latest() (Snapshot, bool) {
	p.init()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.have || p.freshGen != p.gen || p.last.Err != nil || p.Now().Sub(p.last.At) > 2*p.Interval {
		return Snapshot{}, false
	}
	return p.last, true
}

// Subscribe returns a channel receiving every snapshot (the latest one first,
// if any). A slow subscriber only misses intermediate snapshots. Call cancel
// when done.
func (p *Poller) Subscribe() (<-chan Snapshot, func()) {
	p.init()
	ch := make(chan Snapshot, 1)
	p.mu.Lock()
	p.subs[ch] = struct{}{}
	if p.have {
		first := p.last
		first.Events = nil // already delivered to earlier subscribers
		ch <- first
	}
	p.mu.Unlock()
	return ch, func() {
		p.mu.Lock()
		delete(p.subs, ch)
		p.mu.Unlock()
	}
}

// PollOnce performs one poll (Run calls it; tests call it directly).
func (p *Poller) PollOnce(ctx context.Context) {
	p.init()
	now := p.Now()
	p.mu.Lock()
	gen := p.gen // a Kick during this poll may not be reflected in its result
	p.mu.Unlock()
	pctx, cancel := context.WithTimeout(ctx, p.Interval)
	defer cancel()

	nodes, err := p.Source.ListNodes(pctx)
	if err != nil {
		if msg := err.Error(); msg != p.lastErr {
			p.Log.Warn("poller: cannot list nodes", "err", err)
			p.lastErr = msg
		}
		p.publish(Snapshot{At: now, Err: err}, false, gen)
		return
	}
	if p.lastErr != "" {
		p.Log.Info("poller: Headscale reachable again")
		p.lastErr = ""
	}
	var extras map[uint64]hsdb.NodeExtra
	if p.Extras != nil {
		if extras, err = p.Extras.NodeExtras(pctx); err != nil {
			p.Log.Warn("poller: read-only database unavailable", "err", err)
			extras = nil
		}
	}

	if !p.loaded {
		p.state = p.loadState(pctx)
		p.loaded = true
	}
	first := p.state == nil
	cur, events := diff(p.state, nodes, extras, now)
	if first {
		events = nil // nothing to compare with yet
	}
	if len(events) > 0 {
		if err := p.Store.AddNodeEvents(pctx, events); err != nil {
			p.Log.Error("poller: cannot store events", "err", err)
		}
	}
	if first || len(events) > 0 || !sameState(p.state, cur) {
		p.saveState(pctx, cur, now)
	}
	p.state = cur

	if p.Retention > 0 && now.Sub(p.lastPurge) > time.Hour {
		if n, err := p.Store.PurgeNodeEvents(pctx, now.Add(-p.Retention)); err != nil {
			p.Log.Error("poller: purge events", "err", err)
		} else if n > 0 {
			p.Log.Info("poller: purged old events", "count", n)
		}
		p.lastPurge = now
	}
	p.publish(Snapshot{At: now, Nodes: nodes, Extras: extras, Events: events}, true, gen)
}

func (p *Poller) publish(s Snapshot, ok bool, gen uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ok {
		p.last, p.have, p.freshGen = s, true, gen
	} else {
		p.last.Err = s.Err
		p.last.At = s.At
	}
	for ch := range p.subs {
		// Keep only the newest pending snapshot, but never lose events.
		select {
		case old := <-ch:
			s2 := s
			s2.Events = append(slices.Clone(old.Events), s.Events...)
			ch <- s2
		default:
			ch <- s
		}
	}
}

func (p *Poller) loadState(ctx context.Context) map[uint64]nodeState {
	raw, err := p.Store.NodeStates(ctx)
	if err != nil {
		p.Log.Error("poller: cannot load node state", "err", err)
		return nil
	}
	if len(raw) == 0 {
		return nil
	}
	out := make(map[uint64]nodeState, len(raw))
	for id, s := range raw {
		var ns nodeState
		if json.Unmarshal([]byte(s), &ns) == nil {
			out[id] = ns
		}
	}
	return out
}

func (p *Poller) saveState(ctx context.Context, st map[uint64]nodeState, now time.Time) {
	raw := make(map[uint64]string, len(st))
	for id, s := range st {
		b, _ := json.Marshal(s)
		raw[id] = string(b)
	}
	if err := p.Store.SaveNodeStates(ctx, raw, now); err != nil {
		p.Log.Error("poller: cannot save node state", "err", err)
	}
}

func sameState(a, b map[uint64]nodeState) bool {
	if len(a) != len(b) {
		return false
	}
	for id, x := range a {
		y, ok := b[id]
		if !ok || x.Name != y.Name || x.User != y.User || x.Online != y.Online || x.ClientVersion != y.ClientVersion ||
			x.OS != y.OS || x.HasExtra != y.HasExtra || !slices.Equal(x.Endpoints, y.Endpoints) {
			return false
		}
	}
	return true
}

// diff builds the new state and the events between prev and the nodes now.
// Database fields are compared only when both sides have them, so a database
// outage does not produce bogus changes.
func diff(prev map[uint64]nodeState, nodes []*v1.Node, extras map[uint64]hsdb.NodeExtra, now time.Time) (map[uint64]nodeState, []store.NodeEvent) {
	cur := make(map[uint64]nodeState, len(nodes))
	var evs []store.NodeEvent
	ev := func(id uint64, s nodeState, typ, old, new string) {
		evs = append(evs, store.NodeEvent{At: now, NodeID: id, NodeName: s.Name, User: s.User, Type: typ, Old: old, New: new})
	}
	for _, n := range nodes {
		s := nodeState{Name: n.GetGivenName(), User: n.GetUser().GetName(), Online: n.GetOnline()}
		old, known := prev[n.GetId()]
		if x, ok := extras[n.GetId()]; ok && extras != nil {
			s.HasExtra = true
			s.Endpoints = slices.Sorted(slices.Values(x.Endpoints))
			s.ClientVersion = x.ClientVersion
			s.OS = x.OS
		} else if known {
			// No database this time: carry the old values over.
			s.HasExtra, s.Endpoints, s.ClientVersion, s.OS = old.HasExtra, old.Endpoints, old.ClientVersion, old.OS
		}
		cur[n.GetId()] = s

		if !known {
			if prev != nil {
				ev(n.GetId(), s, EventAdded, "", s.Name)
				if s.Online {
					ev(n.GetId(), s, EventOnline, "", "")
				}
			}
			continue
		}
		if old.Name != s.Name {
			ev(n.GetId(), s, EventRenamed, old.Name, s.Name)
		}
		if old.Online != s.Online {
			if s.Online {
				ev(n.GetId(), s, EventOnline, "", "")
			} else {
				ev(n.GetId(), s, EventOffline, "", "")
			}
		}
		if old.HasExtra && s.HasExtra {
			if !slices.Equal(old.Endpoints, s.Endpoints) {
				ev(n.GetId(), s, EventEndpoints, join(old.Endpoints), join(s.Endpoints))
			}
			if old.ClientVersion != s.ClientVersion && s.ClientVersion != "" {
				ev(n.GetId(), s, EventClientVersion, old.ClientVersion, s.ClientVersion)
			}
			if old.OS != s.OS && s.OS != "" {
				ev(n.GetId(), s, EventOS, old.OS, s.OS)
			}
		}
	}
	gone := []uint64{}
	for id := range prev {
		if _, ok := cur[id]; !ok {
			gone = append(gone, id)
		}
	}
	slices.Sort(gone)
	for _, id := range gone {
		ev(id, prev[id], EventRemoved, prev[id].Name, "")
	}
	return cur, evs
}

func join(s []string) string {
	b, _ := json.Marshal(s)
	if s == nil {
		return "[]"
	}
	return string(b)
}
