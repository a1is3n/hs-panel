package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/a1is3n/hs-panel/internal/store"
)

// maxPolicySize caps a policy accepted from the editor.
const maxPolicySize = 512 << 10

// PolicyView is Headscale's current policy.
type PolicyView struct {
	Policy    string     `json:"policy"`
	SHA256    string     `json:"sha256"`
	UpdatedAt *time.Time `json:"updated_at"`
	// Editable is false when Headscale reads the policy from a file
	// (policy.mode: file); it then refuses changes over the API.
	Editable bool `json:"editable"`
}

func policyView(res *v1.GetPolicyResponse) PolicyView {
	return PolicyView{
		Policy: res.GetPolicy(), SHA256: store.PolicyHash(res.GetPolicy()),
		UpdatedAt: ts(res.GetUpdatedAt()),
		// Headscale only sets updated_at in database mode.
		Editable: res.GetUpdatedAt() != nil,
	}
}

func (s *Server) getPolicy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().GetPolicy(ctx, &v1.GetPolicyRequest{})
	if err != nil {
		s.writeHSError(w, "get policy", err)
		return
	}
	writeJSON(w, http.StatusOK, policyView(res))
}

// checkPolicyText validates what the panel itself can check.
func checkPolicyText(w http.ResponseWriter, p string) bool {
	if strings.TrimSpace(p) == "" || len(p) > maxPolicySize || !utf8.ValidString(p) {
		writeError(w, http.StatusBadRequest, "invalid_policy_text")
		return false
	}
	return true
}

// hsCheckPolicy asks Headscale to validate a policy against its users and
// nodes. ok is false if a response was written.
func (s *Server) hsCheckPolicy(ctx context.Context, w http.ResponseWriter, policy string) bool {
	_, err := s.Headscale.API().CheckPolicy(ctx, &v1.CheckPolicyRequest{Policy: policy})
	if err == nil {
		return true
	}
	if status.Code(err) == codes.InvalidArgument {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_policy", "message": status.Convert(err).Message()})
		return false
	}
	s.writeHSError(w, "check policy", err)
	return false
}

func (s *Server) checkPolicy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Policy string `json:"policy"`
	}
	if !decodeJSONMax(w, r, &req, maxPolicySize+4096) || !checkPolicyText(w, req.Policy) {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	if s.hsCheckPolicy(ctx, w, req.Policy) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

type policySaveRequest struct {
	Policy string `json:"policy"`
	// BaseSHA256 is the hash of the policy the editor started from; the save
	// is refused if Headscale's policy changed meanwhile.
	BaseSHA256 string `json:"base_sha256"`
	Note       string `json:"note"`
}

func (s *Server) savePolicy(w http.ResponseWriter, r *http.Request) {
	var req policySaveRequest
	if !decodeJSONMax(w, r, &req, maxPolicySize+4096) || !checkPolicyText(w, req.Policy) {
		return
	}
	s.applyPolicy(w, r, req, store.PolicySourcePanel, 0)
}

func (s *Server) restorePolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		BaseSHA256 string `json:"base_sha256"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	v, err := s.Store.GetPolicyVersion(r.Context(), int64(id))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		s.log().Error("policy version", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	s.applyPolicy(w, r, policySaveRequest{Policy: v.Policy, BaseSHA256: req.BaseSHA256,
		Note: "restored version " + strconv.FormatInt(v.ID, 10)}, store.PolicySourceRestore, v.ID)
}

// applyPolicy validates and saves a policy, keeping the history complete:
// a policy changed outside the panel is stored before it is replaced.
func (s *Server) applyPolicy(w http.ResponseWriter, r *http.Request, req policySaveRequest, source string, restoredFrom int64) {
	s.policyMu.Lock()
	defer s.policyMu.Unlock()

	ctx, cancel := s.hsCall(r)
	defer cancel()
	cur, err := s.Headscale.API().GetPolicy(ctx, &v1.GetPolicyRequest{})
	if err != nil {
		s.writeHSError(w, "get policy", err)
		return
	}
	curHash := store.PolicyHash(cur.GetPolicy())
	if req.BaseSHA256 != curHash {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "policy_changed", "current_sha256": curHash})
		return
	}
	if req.Policy == cur.GetPolicy() {
		writeJSON(w, http.StatusOK, map[string]any{"unchanged": true, "policy": policyView(cur)})
		return
	}
	if !s.hsCheckPolicy(ctx, w, req.Policy) {
		return
	}

	// Keep the version being replaced if the history does not have it yet.
	latest, err := s.Store.LatestPolicyHash(ctx)
	if err != nil {
		s.log().Error("policy history", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	if latest != curHash && strings.TrimSpace(cur.GetPolicy()) != "" {
		if _, err := s.Store.AddPolicyVersion(ctx, store.PolicyVersion{At: s.now(), Source: store.PolicySourceExternal,
			Policy: cur.GetPolicy()}); err != nil {
			s.log().Error("policy history", "err", err)
			writeError(w, http.StatusInternalServerError, "internal")
			return
		}
	}

	res, err := s.Headscale.API().SetPolicy(ctx, &v1.SetPolicyRequest{Policy: req.Policy})
	note := truncate(strings.TrimSpace(req.Note), 200)
	detail := map[string]any{"before_sha256": curHash, "after_sha256": store.PolicyHash(req.Policy),
		"before_size": len(cur.GetPolicy()), "after_size": len(req.Policy), "note": note}
	if restoredFrom != 0 {
		detail["restored_version"] = restoredFrom
	}
	action := "policy.update"
	if source == store.PolicySourceRestore {
		action = "policy.restore"
	}
	if err != nil {
		s.auditWrite(r, action, "policy", err, detail)
		if status.Code(err) == codes.InvalidArgument {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_policy", "message": status.Convert(err).Message()})
			return
		}
		s.writeHSError(w, "set policy", err)
		return
	}
	id, verr := s.Store.AddPolicyVersion(ctx, store.PolicyVersion{At: s.now(), Actor: sessionFrom(r.Context()).Username,
		Source: source, Policy: req.Policy, Note: note})
	if verr != nil {
		// Headscale has the new policy; only the history entry is missing.
		s.log().Error("policy history: saved policy not recorded", "err", verr)
	}
	detail["version"] = id
	s.auditWrite(r, action, "policy", nil, detail)
	writeJSON(w, http.StatusOK, map[string]any{"policy": PolicyView{Policy: res.GetPolicy(),
		SHA256: store.PolicyHash(res.GetPolicy()), UpdatedAt: ts(res.GetUpdatedAt()), Editable: true}, "version": id})
}

func (s *Server) listPolicyVersions(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListPolicyVersions(r.Context(), 200)
	if err != nil {
		s.log().Error("policy versions", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": list})
}

func (s *Server) getPolicyVersion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "bad_id")
		return
	}
	v, err := s.Store.GetPolicyVersion(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		s.log().Error("policy version", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, v)
}
