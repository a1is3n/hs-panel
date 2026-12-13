package server

import (
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/a1is3n/hs-panel/internal/hsdb"
	"github.com/a1is3n/hs-panel/internal/insight"
	"github.com/a1is3n/hs-panel/internal/store"
	"github.com/a1is3n/hs-panel/internal/tsversion"
)

type fixedReleases struct{ st tsversion.State }

func (f fixedReleases) Latest() tsversion.State { return f.st }

// reportHarness: an office, a VPN and five nodes in different states.
func reportHarness(t *testing.T) *harness {
	hn := newHarness(t)
	day := 24 * time.Hour
	seen := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(hn.now.Add(-d)) }
	u := hn.api.users[1]
	hn.api.nodes = map[uint64]*v1.Node{
		10: {Id: 10, GivenName: "alice-laptop", User: u, Online: true, LastSeen: seen(0)},
		11: {Id: 11, GivenName: "bob-desktop", User: u, Online: true, LastSeen: seen(0)},
		12: {Id: 12, GivenName: "old-kiosk", User: u, LastSeen: seen(40 * day)},
		13: {Id: 13, GivenName: "x-zeynep-lpt", User: u, LastSeen: seen(20 * day)},
		14: {Id: 14, GivenName: "zeynep-new", User: u, Online: true, LastSeen: seen(0)},
		// A tagged server in the office is expected to be online.
		15: {Id: 15, GivenName: "office-router", Tags: []string{"tag:router"}, Online: true, LastSeen: seen(0)},
	}
	hn.srv.DB = fakeDB{extras: map[uint64]hsdb.NodeExtra{
		10: {OS: "windows", ClientVersion: "1.106.5-t1", Endpoints: []string{"10.10.1.5:41641", "198.51.100.20:41641"}},
		11: {OS: "linux", ClientVersion: "1.104.7-t1", Endpoints: []string{"10.9.0.4:41641"}},
		12: {OS: "windows", ClientVersion: "1.80.0", Endpoints: []string{"192.168.1.9:41641"}},
		13: {OS: "windows", ClientVersion: "1.106.5", Hostname: "X-ZEYNEP-LPT"},
		14: {OS: "windows", ClientVersion: "1.106.5", Endpoints: []string{"10.10.7.7:41641"}},
		15: {OS: "linux", ClientVersion: "1.106.5", Endpoints: []string{"10.10.0.1:41641"}},
	}}
	hn.srv.Locations = []insight.Location{
		{Name: "HQ", Kind: "office", Prefixes: []netip.Prefix{netip.MustParsePrefix("10.10.0.0/16")}, OnlineUnexpected: true},
		{Name: "Remote VPN", Kind: "vpn", Prefixes: []netip.Prefix{netip.MustParsePrefix("10.9.0.0/16")}},
	}
	hn.srv.Cleanup = CleanupConfig{OfflineWarn: 14 * day, OfflineRemove: 30 * day, DuplicateStale: 7 * day,
		BackupDir: t.TempDir(), KeepBackups: 5}
	hn.srv.Releases = fixedReleases{tsversion.State{Latest: &insight.Latest{Version: insight.Version{Major: 1, Minor: 106, Patch: 5}}, Source: "url", CheckedAt: hn.now}}
	return hn
}

func TestLocationReport(t *testing.T) {
	hn := reportHarness(t)
	sess, _ := hn.login("viewer", "viewer-pass")
	w := hn.do(req{path: "/api/v1/reports/locations", cookie: sess})
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	rep := decode[locationReport](t, w.Body.Bytes())
	var names []string
	for _, l := range rep.Locations {
		names = append(names, l.Name+"/"+l.Kind)
	}
	if !slices.Equal(names, []string{"HQ/office", "Remote VPN/vpn", "/outside", "/unknown"}) {
		t.Fatalf("rows: %v", names)
	}
	if hq := rep.Locations[0]; hq.Total != 3 || hq.Online != 3 || !hq.OnlineUnexpected {
		t.Fatalf("HQ: %+v", hq)
	}
	if k := rep.Kinds; k["outside"].Total != 1 || k["unknown"].Total != 1 || k["vpn"].Online != 1 {
		t.Fatalf("kinds: %+v", k)
	}
	if len(rep.Unexpected) != 2 || rep.Unexpected[0].ID != 10 || rep.Unexpected[1].ID != 14 {
		t.Fatalf("unexpected: %+v", rep.Unexpected)
	}
	// The node list carries the place as well.
	nodes := decode[nodesBody](t, hn.do(req{path: "/api/v1/nodes", cookie: sess}).Body.Bytes())
	if l := nodes.Nodes[0].Location; l == nil || l.Name != "HQ" || nodes.Nodes[1].VersionStatus != "outdated" {
		t.Fatalf("node view: %+v %q", l, nodes.Nodes[1].VersionStatus)
	}
}

func TestCleanupReport(t *testing.T) {
	hn := reportHarness(t)
	sess, _ := hn.login("viewer", "viewer-pass")
	rep := decode[cleanupReport](t, hn.do(req{path: "/api/v1/reports/cleanup", cookie: sess}).Body.Bytes())
	if rep.WarnDays != 14 || rep.RemoveDays != 30 || !rep.BackupsEnabled {
		t.Fatalf("settings: %+v", rep)
	}
	if len(rep.Stale) != 2 || rep.Stale[0].Node.ID != 12 || !rep.Stale[0].Remove || rep.Stale[0].OfflineDays != 40 ||
		rep.Stale[1].Node.ID != 13 || rep.Stale[1].Remove {
		t.Fatalf("stale: %+v", rep.Stale)
	}
	if len(rep.Duplicates) != 1 || rep.Duplicates[0].Keep.ID != 14 || rep.Duplicates[0].Older.ID != 13 || rep.Duplicates[0].MatchOlder != "zeynep" {
		t.Fatalf("duplicates: %+v", rep.Duplicates)
	}
}

func TestCleanupDelete(t *testing.T) {
	hn := reportHarness(t)
	var backups []string
	hn.srv.DB = fakeDB{backup: func(dir string) (string, error) {
		backups = append(backups, dir)
		return dir + "/headscale-20300101-000000.000.sqlite", nil
	}}
	path := "/api/v1/cleanup/delete"
	viewer, vcsrf := hn.login("viewer", "viewer-pass")
	if w := hn.do(req{method: "POST", path: path, cookie: viewer, csrf: vcsrf, body: `{"nodes":[{"id":12,"name":"old-kiosk"}]}`}); w.Code != http.StatusForbidden {
		t.Fatalf("viewer: %d", w.Code)
	}
	sess, csrf := hn.login("admin", "admin-pass")
	post := func(body string) (int, string) {
		w := hn.do(req{method: "POST", path: path, cookie: sess, csrf: csrf, body: body})
		return w.Code, w.Body.String()
	}
	// A name that no longer matches (renamed or replaced node) stops everything.
	if c, b := post(`{"nodes":[{"id":12,"name":"old-kiosk"},{"id":13,"name":"renamed"}]}`); c != http.StatusConflict || !strings.Contains(b, "node_changed") {
		t.Fatalf("changed: %d %s", c, b)
	}
	if c, _ := post(`{"nodes":[{"id":12,"name":"old-kiosk"},{"id":12,"name":"old-kiosk"}]}`); c != http.StatusConflict {
		t.Fatalf("repeated id: %d", c)
	}
	if c, _ := post(`{"nodes":[]}`); c != http.StatusBadRequest {
		t.Fatalf("empty: %d", c)
	}
	if len(backups) != 0 || hn.api.nodes[12] == nil {
		t.Fatal("nothing must happen before the checks pass")
	}

	c, b := post(`{"nodes":[{"id":12,"name":"old-kiosk"},{"id":13,"name":"x-zeynep-lpt"}]}`)
	if c != 200 || !strings.Contains(b, `"backup":"headscale-20300101-000000.000.sqlite"`) {
		t.Fatalf("delete: %d %s", c, b)
	}
	if len(backups) != 1 || hn.api.nodes[12] != nil || hn.api.nodes[13] != nil || hn.api.nodes[14] == nil {
		t.Fatalf("backups %v, nodes %v", backups, hn.api.nodes)
	}
	// One backup before the deletions, each deletion audited with its name.
	bk, _ := hn.st.ListAudit(t.Context(), store.AuditQuery{Action: "headscale.backup"})
	del, _ := hn.st.ListAudit(t.Context(), store.AuditQuery{Action: "node.delete"})
	if len(bk) != 1 || bk[0].Result != "ok" || len(del) != 2 || !strings.Contains(string(del[0].Detail), "headscale-20300101") {
		t.Fatalf("audit: %+v %+v", bk, del)
	}
}

func TestDeleteStopsWhenBackupFails(t *testing.T) {
	hn := reportHarness(t)
	hn.srv.DB = fakeDB{backup: func(string) (string, error) { return "", errors.New("disk full") }}
	sess, csrf := hn.login("admin", "admin-pass")
	w := hn.do(req{method: "POST", path: "/api/v1/cleanup/delete", cookie: sess, csrf: csrf, body: `{"nodes":[{"id":12,"name":"old-kiosk"}]}`})
	if w.Code != http.StatusInternalServerError || errCode(w) != "backup_failed" {
		t.Fatalf("bulk: %d %s", w.Code, w.Body)
	}
	// The single-node delete takes the same backup first.
	if w := hn.do(req{method: "DELETE", path: "/api/v1/nodes/12", cookie: sess, csrf: csrf}); w.Code != http.StatusInternalServerError {
		t.Fatalf("single: %d", w.Code)
	}
	if hn.api.nodes[12] == nil || slices.Contains(hn.api.calls, "DeleteNode") {
		t.Fatal("deleted without a backup")
	}
	bk, _ := hn.st.ListAudit(t.Context(), store.AuditQuery{Action: "headscale.backup"})
	if len(bk) != 2 || bk[0].Result == "ok" {
		t.Fatalf("audit: %+v", bk)
	}

	// Without the read-only database there is no backup: bulk deletion is
	// refused, single deletion works as before.
	hn.srv.DB = nil
	w = hn.do(req{method: "POST", path: "/api/v1/cleanup/delete", cookie: sess, csrf: csrf, body: `{"nodes":[{"id":12,"name":"old-kiosk"}]}`})
	if w.Code != http.StatusConflict || errCode(w) != "backup_unavailable" {
		t.Fatalf("no db: %d %s", w.Code, w.Body)
	}
}

func TestVersionReport(t *testing.T) {
	hn := reportHarness(t)
	sess, _ := hn.login("viewer", "viewer-pass")
	rep := decode[versionReport](t, hn.do(req{path: "/api/v1/reports/versions", cookie: sess}).Body.Bytes())
	if rep.Latest != "1.106.5" || rep.Source != "url" || rep.CheckedAt == nil {
		t.Fatalf("latest: %+v", rep)
	}
	if len(rep.Versions) != 3 || rep.Versions[0] != (insight.Count{Key: "1.106.5", Count: 4}) {
		t.Fatalf("versions: %+v", rep.Versions)
	}
	if rep.Systems[0] != (insight.Count{Key: "windows", Count: 4}) {
		t.Fatalf("systems: %+v", rep.Systems)
	}
	if len(rep.Outdated) != 2 || rep.Outdated[0].Node.ID != 12 || rep.Outdated[1].Node.ID != 11 || rep.Outdated[0].Latest != "1.106.5" {
		t.Fatalf("outdated: %+v", rep.Outdated)
	}
	// No reference version: nothing is outdated, the distribution still shows.
	hn.srv.Releases = nil
	rep = decode[versionReport](t, hn.do(req{path: "/api/v1/reports/versions", cookie: sess}).Body.Bytes())
	if rep.Latest != "" || len(rep.Outdated) != 0 || len(rep.Versions) != 3 {
		t.Fatalf("no reference: %+v", rep)
	}
}
