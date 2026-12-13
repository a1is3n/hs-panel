package server

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/a1is3n/hs-panel/internal/headscale"
)

// NodePinger pings a node through Headscale (see headscale.Pinger).
type NodePinger interface {
	Ping(ctx context.Context, id uint64) (headscale.PingResult, error)
}

// maxPings bounds concurrent pings; each can take up to ~30 s.
const maxPings = 4

// pingLimiter allows one ping per node and maxPings in total at a time.
type pingLimiter struct {
	mu     sync.Mutex
	active map[uint64]bool
}

func (l *pingLimiter) acquire(id uint64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == nil {
		l.active = map[uint64]bool{}
	}
	if l.active[id] || len(l.active) >= maxPings {
		return false
	}
	l.active[id] = true
	return true
}

func (l *pingLimiter) release(id uint64) {
	l.mu.Lock()
	delete(l.active, id)
	l.mu.Unlock()
}

type pingResponse struct {
	Status    string `json:"status"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
}

// pingNode asks the node, through Headscale, to answer over its session. It
// changes nothing in Headscale, so viewers may use it; it is still recorded in
// the audit log because it reaches the device.
func (s *Server) pingNode(w http.ResponseWriter, r *http.Request) {
	if s.Pinger == nil {
		writeError(w, http.StatusNotFound, "ping_unavailable")
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	node, ok := s.fetchNode(w, r, id)
	if !ok {
		return
	}
	if !s.pings.acquire(id) {
		writeError(w, http.StatusTooManyRequests, "ping_busy")
		return
	}
	defer s.pings.release(id)

	res, err := s.Pinger.Ping(r.Context(), id)
	detail := map[string]any{"status": res.Status}
	if res.Status == headscale.PingOK {
		detail["latency_ms"] = res.Latency.Milliseconds()
	}
	s.auditAction(r, "node.ping", nodeTarget(node), err, detail)
	switch {
	case headscale.IsPingNotFound(err):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, headscale.ErrPingUnrecognised):
		s.log().Error("ping: unrecognised debug page; Headscale version changed?", "node", id)
		writeError(w, http.StatusBadGateway, "ping_unrecognised")
	case err != nil:
		s.log().Error("ping failed", "node", id, "err", err)
		writeError(w, http.StatusBadGateway, "ping_failed")
	default:
		out := pingResponse{Status: res.Status}
		if res.Status == headscale.PingOK {
			out.LatencyMS = max(res.Latency.Milliseconds(), 1)
		}
		writeJSON(w, http.StatusOK, out)
	}
}
