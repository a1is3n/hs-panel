// Package store is hs-panel's own SQLite database (panel.db): sessions and
// the audit log (later also event history and policy versions).
//
// This is the only database the panel writes to. Headscale's database is
// handled by package hsdb, read-only.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // CGO-free SQLite driver
)

// Store wraps panel.db.
type Store struct {
	db *sql.DB
}

// migrations are applied in order; never edit a released entry, append.
var migrations = []string{
	// 1: sessions and audit log
	`CREATE TABLE sessions (
		id_hash      TEXT PRIMARY KEY,           -- SHA-256 of the cookie token
		username     TEXT NOT NULL,
		display_name TEXT NOT NULL,
		role         TEXT NOT NULL,
		provider     TEXT NOT NULL,
		csrf_token   TEXT NOT NULL,
		created_at   INTEGER NOT NULL,           -- unix seconds
		last_seen_at INTEGER NOT NULL,
		expires_at   INTEGER NOT NULL,           -- absolute expiry
		ip           TEXT NOT NULL,
		user_agent   TEXT NOT NULL
	);
	CREATE INDEX sessions_expires ON sessions(expires_at);
	CREATE TABLE audit_log (
		id       INTEGER PRIMARY KEY AUTOINCREMENT,
		at       INTEGER NOT NULL,               -- unix milliseconds
		actor    TEXT NOT NULL,                  -- username, or the attempted name for failed logins
		role     TEXT NOT NULL,
		action   TEXT NOT NULL,                  -- e.g. auth.login, node.rename
		target   TEXT NOT NULL,
		result   TEXT NOT NULL,                  -- ok, denied, failed, error
		detail   TEXT NOT NULL,                  -- JSON: before/after, reason
		ip       TEXT NOT NULL
	);
	CREATE INDEX audit_at ON audit_log(at);`,
	// 2: policy history
	`CREATE TABLE policy_versions (
		id      INTEGER PRIMARY KEY AUTOINCREMENT,
		at      INTEGER NOT NULL,                -- unix milliseconds
		actor   TEXT NOT NULL,                   -- panel user; empty for changes made outside the panel
		source  TEXT NOT NULL,                   -- panel, restore, external
		sha256  TEXT NOT NULL,
		policy  TEXT NOT NULL,
		note    TEXT NOT NULL DEFAULT ''
	);`,
	// 3: node events (poller)
	`CREATE TABLE node_events (
		id        INTEGER PRIMARY KEY AUTOINCREMENT,
		at        INTEGER NOT NULL,              -- unix milliseconds
		node_id   INTEGER NOT NULL,
		node_name TEXT NOT NULL,
		user      TEXT NOT NULL,
		type      TEXT NOT NULL,                 -- e.g. online, offline, endpoints
		old       TEXT NOT NULL DEFAULT '',
		new       TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX node_events_node ON node_events(node_id, id);
	CREATE INDEX node_events_at ON node_events(at);
	CREATE TABLE node_state (
		node_id    INTEGER PRIMARY KEY,
		state      TEXT NOT NULL,                -- JSON, last seen by the poller
		updated_at INTEGER NOT NULL
	);`,
}

// Open opens (creating if needed) panel.db in dir and applies migrations.
func Open(ctx context.Context, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return OpenFile(ctx, filepath.Join(dir, "panel.db"))
}

// OpenFile opens a specific database file (tests use temp files).
func OpenFile(ctx context.Context, path string) (*Store, error) {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "synchronous(NORMAL)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	// One writer avoids SQLITE_BUSY under concurrent requests.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: chmod: %w", err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks the database.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var v int
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	if v > len(migrations) {
		return fmt.Errorf("store: panel.db schema version %d is newer than this binary (%d)", v, len(migrations))
	}
	for i := v; i < len(migrations); i++ {
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, len(migrations))); err != nil {
		return fmt.Errorf("store: set schema version: %w", err)
	}
	return tx.Commit()
}
