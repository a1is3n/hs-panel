package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/a1is3n/hs-panel/internal/store"
)

type policyClient struct {
	t          *testing.T
	hn         *harness
	sess, csrf string
}

func (c policyClient) get() PolicyView {
	c.t.Helper()
	w := c.hn.do(req{path: "/api/v1/policy", cookie: c.sess})
	if w.Code != 200 {
		c.t.Fatalf("get policy: %d %s", w.Code, w.Body)
	}
	return decode[PolicyView](c.t, w.Body.Bytes())
}

func (c policyClient) save(policy, base, note string) (int, map[string]any) {
	c.t.Helper()
	b, _ := json.Marshal(map[string]string{"policy": policy, "base_sha256": base, "note": note})
	w := c.hn.do(req{method: "PUT", path: "/api/v1/policy", body: string(b), cookie: c.sess, csrf: c.csrf})
	return w.Code, decode[map[string]any](c.t, w.Body.Bytes())
}

func TestPolicyInvalidIsNeverSaved(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	c := policyClient{t, hn, sess, csrf}
	cur := c.get()
	if !cur.Editable || !strings.Contains(cur.Policy, "// seeded") || cur.SHA256 != store.PolicyHash(cur.Policy) {
		t.Fatalf("policy view: %+v", cur)
	}

	// Check endpoint reports Headscale's reason.
	w := hn.do(req{method: "POST", path: "/api/v1/policy/check", body: `{"policy":"{\"acls\":[INVALID]}"}`, cookie: sess, csrf: csrf})
	if w.Code != 400 || errCode(w) != "invalid_policy" || !strings.Contains(w.Body.String(), "group:nope") {
		t.Fatalf("check invalid: %d %s", w.Code, w.Body)
	}
	if w := hn.do(req{method: "POST", path: "/api/v1/policy/check", body: `{"policy":"{}"}`, cookie: sess, csrf: csrf}); w.Code != 200 {
		t.Fatalf("check valid: %d", w.Code)
	}

	code, body := c.save(`{"acls":[INVALID]}`, cur.SHA256, "")
	if code != 400 || body["error"] != "invalid_policy" || hn.api.called("SetPolicy") {
		t.Fatalf("invalid save: %d %v", code, body)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", maxPolicySize+1)} {
		if code, _ := c.save(bad, cur.SHA256, ""); code != 400 {
			t.Errorf("bad text accepted (%d bytes): %d", len(bad), code)
		}
	}
	if v, _ := hn.st.ListPolicyVersions(t.Context(), 0); len(v) != 0 {
		t.Fatalf("history after failed saves: %+v", v)
	}
}

func TestPolicySaveHistoryAndRestore(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	c := policyClient{t, hn, sess, csrf}
	orig := c.get()

	code, body := c.save(`{"acls":[{"action":"accept"}]}`, orig.SHA256, "open up")
	if code != 200 {
		t.Fatalf("save: %d %v", code, body)
	}
	// The policy found in Headscale was kept before being replaced.
	vers, _ := hn.st.ListPolicyVersions(t.Context(), 0)
	if len(vers) != 2 || vers[1].Source != store.PolicySourceExternal || vers[1].SHA256 != orig.SHA256 ||
		vers[0].Source != store.PolicySourcePanel || vers[0].Actor != "admin" || vers[0].Note != "open up" {
		t.Fatalf("history: %+v", vers)
	}

	// Saving the same text again is a no-op.
	now := c.get()
	if code, body := c.save(now.Policy, now.SHA256, ""); code != 200 || body["unchanged"] != true {
		t.Fatalf("unchanged: %d %v", code, body)
	}

	// Restore the original (comments included).
	b, _ := json.Marshal(map[string]string{"base_sha256": now.SHA256})
	w := hn.do(req{method: "POST", path: "/api/v1/policy/versions/" + itoa(uint64(vers[1].ID)) + "/restore", body: string(b), cookie: sess, csrf: csrf})
	if w.Code != 200 {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	if got := c.get(); got.Policy != orig.Policy {
		t.Fatalf("restored policy differs:\n%s", got.Policy)
	}
	vers, _ = hn.st.ListPolicyVersions(t.Context(), 0)
	if len(vers) != 3 || vers[0].Source != store.PolicySourceRestore || vers[0].SHA256 != orig.SHA256 {
		t.Fatalf("history after restore: %+v", vers)
	}

	// Version text is readable by viewers.
	vs, _ := hn.login("viewer", "viewer-pass")
	w = hn.do(req{path: "/api/v1/policy/versions/" + itoa(uint64(vers[2].ID)), cookie: vs})
	if w.Code != 200 || decode[store.PolicyVersion](t, w.Body.Bytes()).Policy != orig.Policy {
		t.Fatalf("version text: %d", w.Code)
	}

	entries, _ := hn.st.ListAudit(t.Context(), store.AuditQuery{})
	var actions []string
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "policy.") {
			actions = append(actions, e.Action+":"+e.Result)
		}
	}
	if strings.Join(actions, " ") != "policy.restore:ok policy.update:ok" {
		t.Fatalf("audit: %v", actions)
	}
	// The audit log holds hashes, not the policy text.
	for _, e := range entries {
		if strings.Contains(string(e.Detail), "acls") {
			t.Fatalf("policy text in audit detail: %s", e.Detail)
		}
	}
}

func TestPolicyConcurrentChangeIsRefused(t *testing.T) {
	hn := newHarness(t)
	sess, csrf := hn.login("admin", "admin-pass")
	c := policyClient{t, hn, sess, csrf}
	base := c.get()
	hn.api.setExternal(`{"acls":[], "hosts": {"x": "10.0.0.1"}}`) // someone used the CLI
	code, body := c.save(`{"acls":[]}`, base.SHA256, "")
	if code != http.StatusConflict || body["error"] != "policy_changed" || hn.api.called("SetPolicy") {
		t.Fatalf("stale save: %d %v", code, body)
	}
	// Saving on top of the new state records the external change first.
	cur := c.get()
	if code, _ := c.save(`{"acls":[]}`, cur.SHA256, ""); code != 200 {
		t.Fatalf("fresh save: %d", code)
	}
	vers, _ := hn.st.ListPolicyVersions(t.Context(), 0)
	if len(vers) != 2 || vers[1].Source != store.PolicySourceExternal || !strings.Contains(c.version(vers[1].ID), `"x"`) {
		t.Fatalf("external change not kept: %+v", vers)
	}
}

func (c policyClient) version(id int64) string {
	v, _ := c.hn.st.GetPolicyVersion(c.t.Context(), id)
	return v.Policy
}

func TestPolicyFileModeAndRoles(t *testing.T) {
	hn := newHarness(t)
	hn.api.policyFile = true
	sess, csrf := hn.login("admin", "admin-pass")
	c := policyClient{t, hn, sess, csrf}
	cur := c.get()
	if cur.Editable {
		t.Fatal("file mode reported as editable")
	}
	if code, _ := c.save(`{"acls":[]}`, cur.SHA256, ""); code != http.StatusBadGateway {
		t.Fatalf("file mode save: %d", code)
	}

	vs, vc := hn.login("viewer", "viewer-pass")
	for _, r := range []req{
		{method: "PUT", path: "/api/v1/policy", body: `{"policy":"{}","base_sha256":""}`},
		{method: "POST", path: "/api/v1/policy/check", body: `{"policy":"{}"}`},
		{method: "POST", path: "/api/v1/policy/versions/1/restore", body: `{"base_sha256":""}`},
	} {
		r.cookie, r.csrf = vs, vc
		if w := hn.do(r); w.Code != http.StatusForbidden {
			t.Errorf("viewer %s %s: %d", r.method, r.path, w.Code)
		}
	}
	if w := hn.do(req{path: "/api/v1/policy", cookie: vs}); w.Code != 200 {
		t.Fatalf("viewer read: %d", w.Code)
	}
}
