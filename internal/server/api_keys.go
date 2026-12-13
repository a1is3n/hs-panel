package server

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/a1is3n/hs-panel/internal/store"
)

// APIKeyPrefix extracts the public prefix of a Headscale API key
// ("hskey-api-<12 chars>-<secret>"); empty if the format is unknown.
func APIKeyPrefix(key string) string {
	rest, ok := strings.CutPrefix(key, "hskey-api-")
	if !ok || len(rest) < 13 || rest[12] != '-' {
		return ""
	}
	return rest[:12]
}

// normalizeAPIKeyPrefix turns the display form Headscale lists into the
// stored prefix it looks keys up by: "hskey-api-<12 chars>-***" for current
// keys, "<prefix>***" for legacy keys (7 to 10 characters, may contain "-"
// and "_"). A bare prefix is returned unchanged.
func normalizeAPIKeyPrefix(p string) string {
	if rest, ok := strings.CutPrefix(p, "hskey-api-"); ok && len(rest) >= 12 {
		return rest[:12]
	}
	return strings.TrimSuffix(p, "***")
}

func (s *Server) auditDenied(r *http.Request, action, target string, detail any) {
	sess := sessionFrom(r.Context())
	s.audit(r, store.AuditEntry{Actor: sess.Username, Role: sess.Role, Action: action, Target: target, Result: store.ResultDenied}, detail)
}

// ---- pre-auth keys ----

func (s *Server) listPreAuthKeys(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().ListPreAuthKeys(ctx, &v1.ListPreAuthKeysRequest{})
	if err != nil {
		s.writeHSError(w, "list pre-auth keys", err)
		return
	}
	out := make([]PreAuthKeyView, 0, len(res.GetPreAuthKeys()))
	for _, k := range res.GetPreAuthKeys() {
		out = append(out, s.preAuthKeyView(k))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"keys": out})
}

// maxKeyLifetime caps pre-auth key validity created from the panel.
const maxKeyLifetime = 365 * 24 * time.Hour

func (s *Server) createPreAuthKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID    uint64   `json:"user_id"`
		Reusable  bool     `json:"reusable"`
		Ephemeral bool     `json:"ephemeral"`
		ExpiresIn string   `json:"expires_in"` // Go duration, e.g. "24h"
		Tags      []string `json:"tags"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	d, err := time.ParseDuration(req.ExpiresIn)
	if err != nil || d < time.Minute || d > maxKeyLifetime {
		writeError(w, http.StatusBadRequest, "invalid_expiry")
		return
	}
	tags, ok := cleanTags(req.Tags)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_tag")
		return
	}
	if req.UserID == 0 && len(tags) == 0 {
		// Headscale needs an owner: a user, or tags for a tagged node.
		writeError(w, http.StatusBadRequest, "user_or_tags_required")
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().CreatePreAuthKey(ctx, &v1.CreatePreAuthKeyRequest{
		User: req.UserID, Reusable: req.Reusable, Ephemeral: req.Ephemeral,
		Expiration: timestamppb.New(s.now().Add(d)), AclTags: tags,
	})
	// The key itself is never audited or logged.
	detail := map[string]any{"user_id": req.UserID, "reusable": req.Reusable, "ephemeral": req.Ephemeral,
		"expires_in": d.String(), "tags": tags}
	target := "preauthkey:new"
	if err == nil {
		target = "preauthkey:" + itoa(res.GetPreAuthKey().GetId())
	}
	s.auditWrite(r, "preauthkey.create", target, err, detail)
	if err != nil {
		s.writeHSError(w, "create pre-auth key", err)
		return
	}
	k := res.GetPreAuthKey()
	resp := map[string]any{
		"key":      s.preAuthKeyView(k),
		"secret":   k.GetKey(), // shown once
		"commands": deployCommands(s.PublicURL, k.GetKey()),
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, resp)
}

// deployCommands returns ready-to-run login commands for common platforms.
func deployCommands(loginServer, key string) map[string]string {
	if loginServer == "" {
		return nil
	}
	return map[string]string{
		"linux":   "sudo tailscale up --login-server=" + loginServer + " --auth-key=" + key,
		"windows": `& "C:\Program Files\Tailscale\tailscale.exe" up --login-server=` + loginServer + " --auth-key=" + key,
		"macos":   "tailscale up --login-server=" + loginServer + " --auth-key=" + key,
	}
}

func (s *Server) expirePreAuthKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	_, err := s.Headscale.API().ExpirePreAuthKey(ctx, &v1.ExpirePreAuthKeyRequest{Id: id})
	s.auditWrite(r, "preauthkey.expire", "preauthkey:"+itoa(id), err, nil)
	if err != nil {
		s.writeHSError(w, "expire pre-auth key", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deletePreAuthKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	_, err := s.Headscale.API().DeletePreAuthKey(ctx, &v1.DeletePreAuthKeyRequest{Id: id})
	s.auditWrite(r, "preauthkey.delete", "preauthkey:"+itoa(id), err, nil)
	if err != nil {
		s.writeHSError(w, "delete pre-auth key", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- API keys ----

func (s *Server) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().ListApiKeys(ctx, &v1.ListApiKeysRequest{})
	if err != nil {
		s.writeHSError(w, "list API keys", err)
		return
	}
	out := make([]APIKeyView, 0, len(res.GetApiKeys()))
	for _, k := range res.GetApiKeys() {
		prefix := normalizeAPIKeyPrefix(k.GetPrefix())
		v := APIKeyView{ID: k.GetId(), Prefix: prefix, Expiration: ts(k.GetExpiration()),
			CreatedAt: ts(k.GetCreatedAt()), LastSeen: ts(k.GetLastSeen()),
			Current: s.OwnAPIKeyPrefix != "" && prefix == s.OwnAPIKeyPrefix}
		v.Expired = v.Expiration != nil && !v.Expiration.After(s.now())
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"keys": out, "own_prefix_known": s.OwnAPIKeyPrefix != ""})
}

// apiKeyAction expires or deletes an API key, never the panel's own.
func (s *Server) apiKeyAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		prefix := normalizeAPIKeyPrefix(chi.URLParam(r, "prefix"))
		if len(prefix) < 7 || len(prefix) > 32 || strings.ContainsAny(prefix, "/ ") {
			writeError(w, http.StatusBadRequest, "bad_id")
			return
		}
		target := "apikey:" + prefix
		if s.OwnAPIKeyPrefix == "" || prefix == s.OwnAPIKeyPrefix {
			// Unknown own prefix: refuse all, we cannot tell which key is ours.
			s.auditDenied(r, "apikey."+action, target, map[string]string{"reason": "own_api_key"})
			writeError(w, http.StatusConflict, errOwnKeyCode)
			return
		}
		ctx, cancel := s.hsCall(r)
		defer cancel()
		var err error
		if action == "expire" {
			_, err = s.Headscale.API().ExpireApiKey(ctx, &v1.ExpireApiKeyRequest{Prefix: prefix})
		} else {
			_, err = s.Headscale.API().DeleteApiKey(ctx, &v1.DeleteApiKeyRequest{Prefix: prefix})
		}
		s.auditWrite(r, "apikey."+action, target, err, nil)
		if err != nil {
			s.writeHSError(w, action+" API key", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

const errOwnKeyCode = "own_api_key"
