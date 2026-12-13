package server

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a1is3n/hs-panel/internal/auth"
	"github.com/a1is3n/hs-panel/internal/store"
)

// UserInfo is the public view of the logged-in user.
type UserInfo struct {
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	Role        auth.Role `json:"role"`
}

// SessionInfo is returned by login and /auth/me.
type SessionInfo struct {
	User      UserInfo  `json:"user"`
	CSRFToken string    `json:"csrf_token"`
	ExpiresAt time.Time `json:"expires_at"`
	Features  Features  `json:"features"`
}

// Features lists optional capabilities the UI may offer.
type Features struct {
	// Ping: nodes can be pinged through Headscale's debug listener.
	Ping bool `json:"ping"`
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// auditName makes an attempted login name safe to store and display.
func auditName(u string) string {
	u = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, u)
	if !utf8.ValidString(u) {
		u = strings.ToValidUTF8(u, "?")
	}
	return truncate(u, 64)
}

func (s *Server) audit(r *http.Request, e store.AuditEntry, detail any) {
	e.At = s.now()
	e.IP = clientIP(r, s.TrustedProxies)
	// Record even if the client went away: the change may already be done.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	if err := s.Store.Audit(ctx, e, detail); err != nil {
		// Auditing must not silently disappear: log loudly.
		s.log().Error("audit write failed", "action", e.Action, "actor", e.Actor, "err", err)
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "json_required")
		return
	}
	var req loginRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	ip := clientIP(r, s.TrustedProxies)
	name := auditName(req.Username)
	keys := auth.Keys(req.Username, ip)
	base := store.AuditEntry{Actor: name, Action: "auth.login", Target: s.Auth.Provider.Name()}

	if ok, wait := s.Auth.Limiter.Allowed(keys...); !ok {
		e := base
		e.Result = store.ResultDenied
		s.audit(r, e, map[string]string{"reason": "rate_limited"})
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	id, err := s.Auth.Provider.Authenticate(ctx, req.Username, req.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.Auth.Limiter.Fail(keys...)
		e := base
		e.Result = store.ResultFailed
		s.audit(r, e, map[string]string{"reason": "invalid_credentials"})
		writeError(w, http.StatusUnauthorized, "invalid_credentials")
		return
	case err != nil:
		// Infrastructure failure: not the user's fault, not counted. The
		// error may name servers but never contains the password.
		s.log().Error("login: provider error", "provider", s.Auth.Provider.Name(), "err", err)
		e := base
		e.Result = store.ResultError
		s.audit(r, e, map[string]string{"reason": "provider_unavailable"})
		writeError(w, http.StatusServiceUnavailable, "provider_unavailable")
		return
	}

	role := s.Auth.Roles.Resolve(id.Groups)
	if role == auth.RoleNone {
		e := base
		e.Actor = auditName(id.Username)
		e.Result = store.ResultDenied
		s.audit(r, e, map[string]string{"reason": "no_role"})
		writeError(w, http.StatusForbidden, "no_role")
		return
	}
	s.Auth.Limiter.Reset(keys[0]) // the IP key keeps counting other names

	// A fresh token on every login prevents session fixation; drop any old one.
	if c, err := r.Cookie(s.Auth.CookieName); err == nil && c.Value != "" {
		_ = s.Store.DeleteSession(r.Context(), c.Value)
	}
	token, err1 := store.NewToken()
	csrf, err2 := store.NewToken()
	if err := errors.Join(err1, err2); err != nil {
		s.log().Error("login: token generation failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	now := s.now()
	sess := store.Session{
		Username: id.Username, DisplayName: id.DisplayName, Role: string(role),
		Provider: s.Auth.Provider.Name(), CSRFToken: csrf,
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(s.Auth.MaxLifetime),
		IP: ip, UserAgent: truncate(r.UserAgent(), 256),
	}
	if err := s.Store.CreateSession(r.Context(), token, sess); err != nil {
		s.log().Error("login: create session failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.Auth.CookieName, Value: token, Path: "/",
		HttpOnly: true, Secure: s.Auth.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
	e := base
	e.Actor = auditName(id.Username)
	e.Role = string(role)
	e.Result = store.ResultOK
	s.audit(r, e, nil)
	s.log().Info("login", "user", id.Username, "role", role, "ip", ip)
	writeJSON(w, http.StatusOK, s.sessionInfo(&sess))
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.sessionInfo(sessionFrom(r.Context())))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r.Context())
	if c, err := r.Cookie(s.Auth.CookieName); err == nil {
		if err := s.Store.DeleteSession(r.Context(), c.Value); err != nil {
			s.log().Error("logout: delete session failed", "err", err)
		}
	}
	s.clearCookie(w)
	s.audit(r, store.AuditEntry{Actor: sess.Username, Role: sess.Role, Action: "auth.logout", Result: store.ResultOK}, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	entries, err := s.Store.ListAudit(r.Context(), store.AuditQuery{
		BeforeID: before, Limit: limit, Action: q.Get("action"), Actor: q.Get("actor"),
	})
	if err != nil {
		s.log().Error("list audit failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *Server) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.Auth.CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.Auth.CookieSecure, SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) sessionInfo(sess *store.Session) SessionInfo {
	return SessionInfo{
		User:      UserInfo{Username: sess.Username, DisplayName: sess.DisplayName, Role: auth.Role(sess.Role)},
		CSRFToken: sess.CSRFToken,
		ExpiresAt: sess.ExpiresAt.UTC(),
		Features:  Features{Ping: s.Pinger != nil},
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
