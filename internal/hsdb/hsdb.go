// Package hsdb reads Headscale's SQLite database strictly read-only.
//
// It exists for data the gRPC API does not expose (endpoints, host info).
// The database is opened with mode=ro and query_only, so any write attempt
// fails at the SQLite level, not just by convention.
package hsdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	_ "modernc.org/sqlite" // CGO-free SQLite driver
)

// DB is a read-only handle to Headscale's database.
type DB struct {
	db *sql.DB
}

// DSN returns the read-only connection string for path.
func DSN(path string) string {
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	return "file:" + path + "?" + q.Encode()
}

// Open opens path read-only and verifies it looks like a Headscale database.
func Open(ctx context.Context, path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("hsdb: empty path")
	}
	db, err := sql.Open("sqlite", DSN(path))
	if err != nil {
		return nil, fmt.Errorf("hsdb: open: %w", err)
	}
	d := &DB{db: db}
	if err := d.Ping(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return d, nil
}

// Close closes the handle.
func (d *DB) Close() error { return d.db.Close() }

// Ping checks the database is reachable and has a nodes table.
func (d *DB) Ping(ctx context.Context) error {
	var n int
	err := d.db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='nodes'`).Scan(&n)
	if err != nil {
		return fmt.Errorf("hsdb: ping: %w", err)
	}
	if n != 1 {
		return errors.New("hsdb: not a Headscale database (no nodes table)")
	}
	return nil
}

// NodeCount returns the number of nodes (a cheap sanity check).
func (d *DB) NodeCount(ctx context.Context) (int, error) {
	var n int
	if err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM nodes`).Scan(&n); err != nil {
		return 0, fmt.Errorf("hsdb: count nodes: %w", err)
	}
	return n, nil
}

// NodeExtra is per-node data the gRPC API does not expose. All of it comes
// from what the client last reported and may be stale.
type NodeExtra struct {
	Hostname      string   `json:"hostname"`
	OS            string   `json:"os"`
	OSVersion     string   `json:"os_version"`
	ClientVersion string   `json:"client_version"` // tailscale IPNVersion
	DeviceModel   string   `json:"device_model,omitempty"`
	Endpoints     []string `json:"endpoints"`
	// UpdatedAt is when Headscale last wrote the node row.
	UpdatedAt time.Time `json:"updated_at"`
}

// hostinfo mirrors the fields of tailcfg.Hostinfo the panel uses.
type hostinfo struct {
	IPNVersion  string
	OS          string
	OSVersion   string
	Hostname    string
	DeviceModel string
}

// NodeExtras returns extra data keyed by node ID. Rows with unparsable JSON
// still appear, with the fields that could be read.
func (d *DB) NodeExtras(ctx context.Context) (map[uint64]NodeExtra, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id, COALESCE(hostname,''), COALESCE(host_info,''),
		COALESCE(endpoints,''), COALESCE(CAST(updated_at AS TEXT),'') FROM nodes WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("hsdb: node extras: %w", err)
	}
	defer rows.Close()
	out := map[uint64]NodeExtra{}
	for rows.Next() {
		var id uint64
		var hostname, hi, ep, updated string
		if err := rows.Scan(&id, &hostname, &hi, &ep, &updated); err != nil {
			return nil, fmt.Errorf("hsdb: node extras: %w", err)
		}
		x := NodeExtra{Hostname: hostname, Endpoints: []string{}}
		var h hostinfo
		if hi != "" && json.Unmarshal([]byte(hi), &h) == nil {
			x.OS, x.OSVersion, x.ClientVersion, x.DeviceModel = h.OS, h.OSVersion, h.IPNVersion, h.DeviceModel
			if h.Hostname != "" {
				x.Hostname = h.Hostname
			}
		}
		if ep != "" && ep != "null" {
			_ = json.Unmarshal([]byte(ep), &x.Endpoints)
		}
		x.UpdatedAt = parseTime(updated)
		out[id] = x
	}
	return out, rows.Err()
}

// parseTime reads the timestamp formats SQLite/GORM produce.
func parseTime(s string) time.Time {
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02T15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
