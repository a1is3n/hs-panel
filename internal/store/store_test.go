package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, filepath.Join(dir, "panel.db")
}

func TestMigrateIdempotentAndPrivate(t *testing.T) {
	s, path := open(t)
	_ = s.Close()
	s2, err := OpenFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("panel.db mode %o, want 600", st.Mode().Perm())
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	_, path := open(t)
	db, _ := sql.Open("sqlite", "file:"+path)
	_, _ = db.Exec(`PRAGMA user_version = 999`)
	_ = db.Close()
	if _, err := OpenFile(context.Background(), path); err == nil {
		t.Fatal("opened a database from a newer version")
	}
}

func TestSessionLifecycle(t *testing.T) {
	s, path := open(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	tok, err := NewToken()
	if err != nil || len(tok) < 40 {
		t.Fatalf("token: %q %v", tok, err)
	}
	err = s.CreateSession(ctx, tok, Session{
		Username: "alice", DisplayName: "Alice", Role: "admin", Provider: "ldap", CSRFToken: "csrf",
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(12 * time.Hour), IP: "192.0.2.1", UserAgent: "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	// The raw token must not be stored anywhere.
	raw, _ := os.ReadFile(path)
	wal, _ := os.ReadFile(path + "-wal")
	if strings.Contains(string(raw)+string(wal), tok) {
		t.Fatal("raw session token found in panel.db")
	}

	idle := 2 * time.Hour
	got, err := s.TouchSession(ctx, tok, now.Add(90*time.Minute), idle)
	if err != nil || got.Username != "alice" || got.Role != "admin" {
		t.Fatalf("touch: %+v %v", got, err)
	}
	// Activity at +90m keeps it alive at +3h (idle measured from last touch).
	if _, err := s.TouchSession(ctx, tok, now.Add(3*time.Hour), idle); err != nil {
		t.Fatalf("session idled out despite activity: %v", err)
	}
	// Idle too long.
	if _, err := s.TouchSession(ctx, tok, now.Add(6*time.Hour), idle); !errors.Is(err, ErrNoSession) {
		t.Fatalf("idle session still valid: %v", err)
	}
	// Deleted on expiry: even a later in-window time fails.
	if _, err := s.TouchSession(ctx, tok, now.Add(3*time.Hour), idle); !errors.Is(err, ErrNoSession) {
		t.Fatal("expired session was not deleted")
	}
	if _, err := s.TouchSession(ctx, "unknown", now, idle); !errors.Is(err, ErrNoSession) {
		t.Fatal("unknown token accepted")
	}
}

func TestSessionAbsoluteExpiryAndLogout(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	mk := func(tok string) {
		if err := s.CreateSession(ctx, tok, Session{Username: "u", CSRFToken: "c", CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	mk("a")
	mk("b")
	// Touch every 30 minutes: absolute expiry still ends it at +1h.
	if _, err := s.TouchSession(ctx, "a", now.Add(30*time.Minute), time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TouchSession(ctx, "a", now.Add(61*time.Minute), time.Hour); !errors.Is(err, ErrNoSession) {
		t.Fatal("absolute expiry not enforced")
	}
	if err := s.DeleteSession(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TouchSession(ctx, "b", now, time.Hour); !errors.Is(err, ErrNoSession) {
		t.Fatal("logout did not end the session")
	}
	mk("c")
	if n, err := s.PurgeSessions(ctx, now.Add(2*time.Hour), time.Hour); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
}

func TestAudit(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	for i, a := range []string{"auth.login", "auth.login", "auth.logout"} {
		err := s.Audit(ctx, AuditEntry{Actor: "alice", Role: "admin", Action: a, Result: ResultOK, IP: "192.0.2.1",
			At: time.Unix(int64(1_800_000_000+i), 0)}, map[string]any{"n": i})
		if err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.ListAudit(ctx, AuditQuery{})
	if err != nil || len(all) != 3 || all[0].Action != "auth.logout" || string(all[2].Detail) != `{"n":0}` {
		t.Fatalf("list: %+v %v", all, err)
	}
	page, _ := s.ListAudit(ctx, AuditQuery{BeforeID: all[0].ID, Limit: 1})
	if len(page) != 1 || page[0].ID != all[1].ID {
		t.Fatalf("paging: %+v", page)
	}
	logins, _ := s.ListAudit(ctx, AuditQuery{Action: "auth.login", Actor: "ALICE"})
	if len(logins) != 2 {
		t.Fatalf("filter: %d", len(logins))
	}
}

func TestPolicyVersions(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	if h, err := st.LatestPolicyHash(ctx); err != nil || h != "" {
		t.Fatalf("empty: %q %v", h, err)
	}
	id1, _ := st.AddPolicyVersion(ctx, PolicyVersion{Source: PolicySourceExternal, Policy: "{}"})
	id2, err := st.AddPolicyVersion(ctx, PolicyVersion{Actor: "admin", Source: PolicySourcePanel, Policy: `{"acls":[]}`, Note: "çay"})
	if err != nil || id2 <= id1 {
		t.Fatalf("add: %d %v", id2, err)
	}
	if h, _ := st.LatestPolicyHash(ctx); h != PolicyHash(`{"acls":[]}`) {
		t.Fatalf("latest hash: %s", h)
	}
	list, _ := st.ListPolicyVersions(ctx, 0)
	if len(list) != 2 || list[0].ID != id2 || list[0].Policy != "" || list[0].Size != 11 || list[1].Source != PolicySourceExternal {
		t.Fatalf("list: %+v", list)
	}
	v, err := st.GetPolicyVersion(ctx, id2)
	if err != nil || v.Policy != `{"acls":[]}` || v.Actor != "admin" || v.Note != "çay" {
		t.Fatalf("get: %+v %v", v, err)
	}
	if _, err := st.GetPolicyVersion(ctx, 999); err != ErrNotFound {
		t.Fatalf("missing: %v", err)
	}
}

func TestNodeEvents(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	evs := []NodeEvent{
		{At: t0, NodeID: 1, NodeName: "a", User: "u", Type: "online"},
		{At: t0.Add(time.Hour), NodeID: 2, NodeName: "b", User: "u", Type: "offline"},
		{At: t0.Add(2 * time.Hour), NodeID: 1, NodeName: "a", User: "u", Type: "endpoints", Old: "x", New: "y"},
	}
	if err := st.AddNodeEvents(ctx, evs); err != nil || evs[2].ID == 0 {
		t.Fatalf("add: %v %+v", err, evs)
	}
	all, _ := st.ListNodeEvents(ctx, EventQuery{})
	if len(all) != 3 || all[0].Type != "endpoints" || all[0].New != "y" {
		t.Fatalf("all: %+v", all)
	}
	one, _ := st.ListNodeEvents(ctx, EventQuery{NodeID: 1, Types: []string{"online", "offline"}})
	if len(one) != 1 || one[0].Type != "online" {
		t.Fatalf("filtered: %+v", one)
	}
	page, _ := st.ListNodeEvents(ctx, EventQuery{BeforeID: all[0].ID, Limit: 1})
	if len(page) != 1 || page[0].ID != all[1].ID {
		t.Fatalf("page: %+v", page)
	}
	if n, _ := st.PurgeNodeEvents(ctx, t0.Add(90*time.Minute)); n != 2 {
		t.Fatalf("purged %d", n)
	}

	if err := st.SaveNodeStates(ctx, map[uint64]string{1: `{"a":1}`, 2: "{}"}, t0); err != nil {
		t.Fatal(err)
	}
	_ = st.SaveNodeStates(ctx, map[uint64]string{3: "{}"}, t0)
	if s, _ := st.NodeStates(ctx); len(s) != 1 || s[3] != "{}" {
		t.Fatalf("states: %v", s)
	}
}

func TestPeekSessionDoesNotTouch(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	tok, _ := NewToken()
	if err := st.CreateSession(ctx, tok, Session{Username: "u", Role: "admin", CSRFToken: "c",
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(10 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PeekSession(ctx, tok, now.Add(50*time.Minute), time.Hour); err != nil {
		t.Fatal(err)
	}
	// Still idle since login: a peek is not activity.
	if _, err := st.TouchSession(ctx, tok, now.Add(61*time.Minute), time.Hour); err != ErrNoSession {
		t.Fatalf("peek kept the session alive: %v", err)
	}
}
