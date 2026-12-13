package server

import (
	"cmp"
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"

	"github.com/a1is3n/hs-panel/internal/hsdb"
	"github.com/a1is3n/hs-panel/internal/insight"
	"github.com/a1is3n/hs-panel/internal/tsversion"
)

// CleanupConfig holds the cleanup report thresholds and backup settings.
type CleanupConfig struct {
	OfflineWarn    time.Duration
	OfflineRemove  time.Duration
	DuplicateStale time.Duration
	BackupDir      string
	KeepBackups    int
}

// ReleaseSource reports Tailscale's current stable release.
type ReleaseSource interface {
	Latest() tsversion.State
}

func insightNode(v NodeView) insight.Node {
	n := insight.Node{ID: v.ID, Name: v.Name, User: v.User.Name, Online: v.Online}
	if v.LastSeen != nil {
		n.LastSeen = *v.LastSeen
	}
	if v.Extra != nil {
		n.Hostname, n.Endpoints, n.ClientVersion, n.OS = v.Extra.Hostname, v.Extra.Endpoints, v.Extra.ClientVersion, v.Extra.OS
	}
	return n
}

// ---- locations ----

type locationRow struct {
	Name             string `json:"name"`
	Kind             string `json:"kind"`
	OnlineUnexpected bool   `json:"online_unexpected"`
	Total            int    `json:"total"`
	Online           int    `json:"online"`
}

type locationReport struct {
	At time.Time `json:"at"`
	// Configured is false when no locations are set (everything is outside/unknown).
	Configured bool `json:"configured"`
	// Database is false without the read-only database (no endpoints known).
	Database bool `json:"database"`
	// Locations: configured places in configuration order, then outside and unknown.
	Locations []locationRow `json:"locations"`
	// Kinds counts nodes per kind (office, branch, vpn, other, outside, unknown).
	Kinds map[string]locationRow `json:"kinds"`
	// Unexpected lists online, untagged nodes at places marked online_unexpected.
	Unexpected []NodeView `json:"unexpected"`
}

func (s *Server) locationReport(w http.ResponseWriter, r *http.Request) {
	body, err := s.currentNodes(r)
	if err != nil {
		s.writeHSError(w, "location report", err)
		return
	}
	rep := locationReport{At: body.At, Configured: len(s.Locations) > 0, Database: s.DB != nil,
		Kinds: map[string]locationRow{}, Unexpected: []NodeView{}}
	rows := map[string]*locationRow{}
	var order []string
	add := func(key string, row locationRow) *locationRow {
		if rows[key] == nil {
			rows[key] = &row
			order = append(order, key)
		}
		return rows[key]
	}
	for _, l := range s.Locations {
		add("loc:"+l.Name, locationRow{Name: l.Name, Kind: l.Kind, OnlineUnexpected: l.OnlineUnexpected})
	}
	add("kind:"+insight.KindOutside, locationRow{Kind: insight.KindOutside})
	add("kind:"+insight.KindUnknown, locationRow{Kind: insight.KindUnknown})
	for _, n := range body.Nodes {
		place := insight.Place{Kind: insight.KindUnknown}
		if n.Location != nil {
			place = *n.Location
		}
		key := "kind:" + place.Kind
		if place.Name != "" {
			key = "loc:" + place.Name
		}
		row := add(key, locationRow{Name: place.Name, Kind: place.Kind})
		k := rep.Kinds[place.Kind]
		k.Kind = place.Kind
		row.Total++
		k.Total++
		if n.Online {
			row.Online++
			k.Online++
			// Tagged nodes are infrastructure (routers, servers) that is
			// meant to stay connected; only user devices are flagged.
			if place.OnlineUnexpected && len(n.Tags) == 0 {
				rep.Unexpected = append(rep.Unexpected, n)
			}
		}
		rep.Kinds[place.Kind] = k
	}
	for _, key := range order {
		rep.Locations = append(rep.Locations, *rows[key])
	}
	writeJSON(w, http.StatusOK, rep)
}

// ---- cleanup ----

type staleRow struct {
	Node NodeView `json:"node"`
	// OfflineDays is -1 for a node never seen.
	OfflineDays int  `json:"offline_days"`
	Remove      bool `json:"remove"`
}

type duplicateRow struct {
	Keep       NodeView `json:"keep"`
	Older      NodeView `json:"older"`
	MatchKeep  string   `json:"match_keep"`
	MatchOlder string   `json:"match_older"`
	SameUser   bool     `json:"same_user"`
}

type cleanupReport struct {
	At             time.Time      `json:"at"`
	WarnDays       int            `json:"warn_days"`
	RemoveDays     int            `json:"remove_days"`
	DuplicateDays  int            `json:"duplicate_days"`
	BackupsEnabled bool           `json:"backups_enabled"`
	Stale          []staleRow     `json:"stale"`
	Duplicates     []duplicateRow `json:"duplicates"`
}

func days(d time.Duration) int { return int(d / (24 * time.Hour)) }

func (s *Server) cleanupReport(w http.ResponseWriter, r *http.Request) {
	body, err := s.currentNodes(r)
	if err != nil {
		s.writeHSError(w, "cleanup report", err)
		return
	}
	views := map[uint64]NodeView{}
	nodes := make([]insight.Node, 0, len(body.Nodes))
	for _, v := range body.Nodes {
		views[v.ID] = v
		nodes = append(nodes, insightNode(v))
	}
	c := s.Cleanup
	rep := cleanupReport{At: body.At, WarnDays: days(c.OfflineWarn), RemoveDays: days(c.OfflineRemove),
		DuplicateDays: days(c.DuplicateStale), BackupsEnabled: s.DB != nil && c.BackupDir != "",
		Stale: []staleRow{}, Duplicates: []duplicateRow{}}
	now := s.now()
	for _, st := range insight.Stale(nodes, now, c.OfflineWarn, c.OfflineRemove) {
		d := days(st.OfflineFor)
		if st.Node.LastSeen.IsZero() {
			d = -1
		}
		rep.Stale = append(rep.Stale, staleRow{Node: views[st.Node.ID], OfflineDays: d, Remove: st.Remove})
	}
	for _, p := range insight.Duplicates(nodes, now, c.DuplicateStale) {
		rep.Duplicates = append(rep.Duplicates, duplicateRow{Keep: views[p.Keep.ID], Older: views[p.Older.ID],
			MatchKeep: p.MatchKeep, MatchOlder: p.MatchOlder, SameUser: p.SameUser})
	}
	writeJSON(w, http.StatusOK, rep)
}

// maxCleanupDelete bounds one bulk deletion.
const maxCleanupDelete = 50

type cleanupDeleteRequest struct {
	// Nodes lists what the administrator confirmed: the name must still be
	// the node's name, so a renamed or replaced node is never deleted blindly.
	Nodes []struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
	} `json:"nodes"`
}

type deleteResult struct {
	ID    uint64 `json:"id"`
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// cleanupDelete deletes the confirmed nodes after backing up Headscale's
// database. Without a successful backup nothing is deleted.
func (s *Server) cleanupDelete(w http.ResponseWriter, r *http.Request) {
	var req cleanupDeleteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Nodes) == 0 || len(req.Nodes) > maxCleanupDelete {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if s.DB == nil || s.Cleanup.BackupDir == "" {
		writeError(w, http.StatusConflict, "backup_unavailable")
		return
	}
	s.deleteMu.Lock()
	defer s.deleteMu.Unlock()

	// Check against Headscale itself, not a cached snapshot.
	ctx, cancel := s.hsCall(r)
	res, err := s.Headscale.API().ListNodes(ctx, &v1.ListNodesRequest{})
	cancel()
	if err != nil {
		s.writeHSError(w, "cleanup: list nodes", err)
		return
	}
	current := map[uint64]*v1.Node{}
	for _, n := range res.GetNodes() {
		current[n.GetId()] = n
	}
	seen := map[uint64]bool{}
	for _, c := range req.Nodes {
		n := current[c.ID]
		if seen[c.ID] || n == nil || n.GetGivenName() != c.Name {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "node_changed", "id": c.ID, "name": c.Name})
			return
		}
		seen[c.ID] = true
	}

	backup, ok := s.backupBeforeDelete(w, r, strconv.Itoa(len(req.Nodes))+" nodes")
	if !ok {
		return
	}
	out := make([]deleteResult, 0, len(req.Nodes))
	for _, c := range req.Nodes {
		n := current[c.ID]
		ctx, cancel := s.hsCall(r)
		_, err := s.Headscale.API().DeleteNode(ctx, &v1.DeleteNodeRequest{NodeId: c.ID})
		cancel()
		s.auditWrite(r, "node.delete", nodeTarget(n), err, map[string]any{
			"user": n.GetUser().GetName(), "ips": n.GetIpAddresses(), "tags": n.GetTags(),
			"approved_routes": n.GetApprovedRoutes(), "backup": backup, "via": "cleanup",
		})
		row := deleteResult{ID: c.ID, Name: c.Name, OK: err == nil}
		if err != nil {
			row.Error = hsErrorMessage(err)
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"backup": backup, "results": out})
}

// backupBeforeDelete backs up Headscale's database before a deletion and
// records it. It returns the backup's file name; on failure it has written
// the error response and returns false. Without a database it returns ""
// and true (single deletions then proceed as before).
func (s *Server) backupBeforeDelete(w http.ResponseWriter, r *http.Request, what string) (string, bool) {
	if s.DB == nil || s.Cleanup.BackupDir == "" {
		return "", true
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
	defer cancel()
	path, err := s.DB.Backup(ctx, s.Cleanup.BackupDir, s.now())
	name := filepath.Base(path)
	s.auditAction(r, "headscale.backup", what, err, map[string]any{"file": name})
	if err != nil {
		s.log().Error("backup before delete failed; nothing deleted", "err", err)
		writeError(w, http.StatusInternalServerError, "backup_failed")
		return "", false
	}
	if removed, err := hsdb.PruneBackups(s.Cleanup.BackupDir, max(s.Cleanup.KeepBackups, 1)); err != nil {
		s.log().Warn("pruning old backups failed", "err", err)
	} else if len(removed) > 0 {
		s.log().Info("removed old backups", "count", len(removed))
	}
	return name, true
}

// ---- versions ----

type outdatedRow struct {
	Node   NodeView `json:"node"`
	Latest string   `json:"latest"`
}

type versionReport struct {
	At        time.Time         `json:"at"`
	Database  bool              `json:"database"`
	Latest    string            `json:"latest,omitempty"`
	LatestOS  map[string]string `json:"latest_by_os,omitempty"`
	Source    string            `json:"source,omitempty"`
	CheckedAt *time.Time        `json:"checked_at,omitempty"`
	Error     string            `json:"error,omitempty"`
	Versions  []insight.Count   `json:"versions"`
	Systems   []insight.Count   `json:"systems"`
	Outdated  []outdatedRow     `json:"outdated"`
}

func (s *Server) versionReport(w http.ResponseWriter, r *http.Request) {
	body, err := s.currentNodes(r)
	if err != nil {
		s.writeHSError(w, "version report", err)
		return
	}
	rep := versionReport{At: body.At, Database: s.DB != nil, Outdated: []outdatedRow{}}
	var latest *insight.Latest
	if s.Releases != nil {
		st := s.Releases.Latest()
		latest, rep.Source, rep.Error = st.Latest, st.Source, st.Error
		if !st.CheckedAt.IsZero() {
			t := st.CheckedAt
			rep.CheckedAt = &t
		}
	}
	if latest != nil {
		rep.Latest = latest.Version.String()
		if len(latest.ByOS) > 0 {
			rep.LatestOS = map[string]string{}
			for os, v := range latest.ByOS {
				rep.LatestOS[os] = v.String()
			}
		}
	}
	nodes := make([]insight.Node, 0, len(body.Nodes))
	for _, v := range body.Nodes {
		if v.Extra == nil {
			continue
		}
		n := insightNode(v)
		nodes = append(nodes, n)
		if v.VersionStatus == insight.VersionOutdated {
			rep.Outdated = append(rep.Outdated, outdatedRow{Node: v, Latest: latest.For(n.OS).String()})
		}
	}
	rep.Versions, rep.Systems = insight.Distribution(nodes)
	if rep.Versions == nil {
		rep.Versions, rep.Systems = []insight.Count{}, []insight.Count{}
	}
	// Oldest first: the most urgent on top.
	slices.SortStableFunc(rep.Outdated, func(a, b outdatedRow) int {
		va, _ := insight.ParseVersion(a.Node.Extra.ClientVersion)
		vb, _ := insight.ParseVersion(b.Node.Extra.ClientVersion)
		return cmp.Or(va.Compare(vb), cmp.Compare(a.Node.Name, b.Node.Name))
	})
	writeJSON(w, http.StatusOK, rep)
}
