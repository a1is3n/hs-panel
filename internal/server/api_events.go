package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a1is3n/hs-panel/internal/poller"
	"github.com/a1is3n/hs-panel/internal/store"
)

// NodeFeed is the poller as the server sees it.
type NodeFeed interface {
	Latest() (poller.Snapshot, bool)
	Subscribe() (<-chan poller.Snapshot, func())
	Kick()
}

// eventTypes lists the types a client may filter on.
var eventTypes = map[string]bool{
	poller.EventAdded: true, poller.EventRemoved: true, poller.EventOnline: true, poller.EventOffline: true,
	poller.EventRenamed: true, poller.EventEndpoints: true, poller.EventClientVersion: true, poller.EventOS: true,
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	q := store.EventQuery{}
	v := r.URL.Query()
	var err error
	if n := v.Get("node"); n != "" {
		if q.NodeID, err = strconv.ParseUint(n, 10, 64); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request")
			return
		}
	}
	if b := v.Get("before"); b != "" {
		if q.BeforeID, err = strconv.ParseInt(b, 10, 64); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request")
			return
		}
	}
	if l := v.Get("limit"); l != "" {
		if q.Limit, err = strconv.Atoi(l); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request")
			return
		}
	}
	if t := v.Get("type"); t != "" {
		for _, typ := range strings.Split(t, ",") {
			if !eventTypes[typ] {
				writeError(w, http.StatusBadRequest, "bad_request")
				return
			}
			q.Types = append(q.Types, typ)
		}
	}
	evs, err := s.Store.ListNodeEvents(r.Context(), q)
	if err != nil {
		s.log().Error("list events", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": evs})
}

// streamInterval is how often the stream re-checks the session and sends a
// comment line to keep proxies from closing an idle connection.
var streamInterval = 25 * time.Second

// stream sends server-sent events: "nodes" with the full node list after
// every poll, "events" with new node events, "error" while Headscale cannot
// be read. The session is re-checked without extending it, so an open tab
// does not keep an idle session alive.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	if s.Feed == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // the server's write timeout must not end the stream
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx: do not buffer
	w.WriteHeader(http.StatusOK)

	cookie, _ := r.Cookie(s.Auth.CookieName)
	ch, cancel := s.Feed.Subscribe()
	defer cancel()
	tick := time.NewTicker(streamInterval)
	defer tick.Stop()

	send := func(event string, v any) bool {
		b, err := json.Marshal(v)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if _, err := fmt.Fprint(w, "retry: 5000\n\n"); err != nil || rc.Flush() != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if cookie == nil {
				return
			}
			if _, err := s.Store.PeekSession(r.Context(), cookie.Value, s.now(), s.Auth.IdleTimeout); err != nil {
				_ = send("session_ended", map[string]string{})
				return
			}
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		case snap := <-ch:
			if snap.Err != nil {
				if !send("error", map[string]string{"error": "headscale_unavailable"}) {
					return
				}
				continue
			}
			if !send("nodes", s.nodesFromSnapshot(snap)) {
				return
			}
			if len(snap.Events) > 0 && !send("events", snap.Events) {
				return
			}
		}
	}
}

// nodesBody is the node list as both GET /nodes and the stream send it.
type nodesBody struct {
	Nodes []NodeView `json:"nodes"`
	At    time.Time  `json:"at"`
}

func (s *Server) nodesFromSnapshot(snap poller.Snapshot) nodesBody {
	out := make([]NodeView, 0, len(snap.Nodes))
	for _, n := range snap.Nodes {
		out = append(out, s.nodeView(n, snap.Extras))
	}
	sortNodes(out)
	return nodesBody{Nodes: out, At: snap.At.UTC()}
}
