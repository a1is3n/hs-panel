// Package hsdb reads Headscale's SQLite database strictly read-only.
//
// It exists for data the gRPC API does not expose (endpoints, host info).
// The database is opened with mode=ro and query_only, so any write attempt
// fails at the SQLite level, not just by convention.
package hsdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"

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
