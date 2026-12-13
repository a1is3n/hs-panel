// Package server is hs-panel's HTTP server: JSON API plus the embedded SPA.
package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/a1is3n/hs-panel/internal/auth"
	"github.com/a1is3n/hs-panel/internal/headscale"
	"github.com/a1is3n/hs-panel/internal/store"
)

// HeadscaleAPI is the subset of the Headscale client the server needs.
type HeadscaleAPI interface {
	Health(ctx context.Context) headscale.Health
}

// DBProbe reports on the read-only Headscale database, if configured.
type DBProbe interface {
	NodeCount(ctx context.Context) (int, error)
}

// Store is the subset of the panel database the server needs.
type Store interface {
	CreateSession(ctx context.Context, token string, s store.Session) error
	TouchSession(ctx context.Context, token string, now time.Time, idle time.Duration) (*store.Session, error)
	DeleteSession(ctx context.Context, token string) error
	Audit(ctx context.Context, e store.AuditEntry, detail any) error
	ListAudit(ctx context.Context, q store.AuditQuery) ([]store.AuditEntry, error)
}

// AuthConfig configures login and sessions.
type AuthConfig struct {
	Provider     auth.Provider
	Roles        auth.RoleMap
	Limiter      *auth.Limiter
	IdleTimeout  time.Duration
	MaxLifetime  time.Duration
	CookieName   string
	CookieSecure bool
}

// Server holds the HTTP handler's dependencies.
type Server struct {
	Version   string
	Headscale HeadscaleAPI
	DB        DBProbe // may be nil
	UI        fs.FS   // may be nil
	Log       *slog.Logger
	Store     Store
	Auth      AuthConfig
	// TrustedProxies are the reverse proxies whose X-Forwarded-For is believed.
	TrustedProxies []netip.Prefix
	// Now is the clock (tests replace it).
	Now func() time.Time
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Handler builds the router.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer, securityHeaders)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(sameOriginForUnsafe)
		r.Post("/auth/login", s.login)

		r.Group(func(r chi.Router) {
			r.Use(s.requireSession)
			r.Get("/auth/me", s.me)
			r.Post("/auth/logout", s.logout)
			r.Get("/health", s.health)

			r.Group(func(r chi.Router) {
				r.Use(requireRole(auth.RoleAdmin))
				r.Get("/audit", s.listAudit)
			})
		})
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "not_found")
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		})
	})
	r.NotFound(s.spa)
	return r
}

// HealthReport is the body of GET /api/v1/health.
type HealthReport struct {
	OK        bool             `json:"ok"`
	Panel     string           `json:"panel_version"`
	Headscale headscale.Health `json:"headscale"`
	DB        *DBHealth        `json:"database,omitempty"`
	Time      time.Time        `json:"time"`
}

// DBHealth describes the read-only database probe.
type DBHealth struct {
	OK    bool   `json:"ok"`
	Nodes int    `json:"nodes"`
	Error string `json:"error,omitempty"`
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	rep := HealthReport{Panel: s.Version, Headscale: s.Headscale.Health(r.Context()), Time: s.now().UTC()}
	rep.OK = rep.Headscale.GRPCOK && rep.Headscale.DatabaseOK
	if s.DB != nil {
		n, err := s.DB.NodeCount(r.Context())
		rep.DB = &DBHealth{OK: err == nil, Nodes: n}
		if err != nil {
			rep.DB.Error = err.Error()
			rep.OK = false
		}
	}
	code := http.StatusOK
	if !rep.OK {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, rep)
}

// spa serves static files and falls back to index.html for client routes.
func (s *Server) spa(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.UI == nil {
		http.Error(w, "web UI not built (run `make web`)", http.StatusNotFound)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if st, err := fs.Stat(s.UI, name); err != nil || st.IsDir() {
		// Missing asset files are real 404s; anything else is a client-side route.
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		name = "index.html"
	}
	if strings.HasPrefix(name, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFileFS(w, r, s.UI, name)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError sends {"error": code}. Codes are stable identifiers the UI
// translates; they never carry internal details.
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
