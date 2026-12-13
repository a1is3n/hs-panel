package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Session is a logged-in browser session.
type Session struct {
	IDHash      string
	Username    string
	DisplayName string
	Role        string
	Provider    string
	CSRFToken   string
	CreatedAt   time.Time
	LastSeenAt  time.Time
	ExpiresAt   time.Time
	IP          string
	UserAgent   string
}

// ErrNoSession means the token is unknown or the session has ended.
var ErrNoSession = errors.New("no such session")

// NewToken returns a random URL-safe token (256 bits).
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken returns the stored form of a session token. Only hashes are
// stored, so a leaked panel.db does not yield usable cookies.
func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// CreateSession stores s under the hash of token.
func (st *Store) CreateSession(ctx context.Context, token string, s Session) error {
	_, err := st.db.ExecContext(ctx, `INSERT INTO sessions
		(id_hash, username, display_name, role, provider, csrf_token, created_at, last_seen_at, expires_at, ip, user_agent)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		HashToken(token), s.Username, s.DisplayName, s.Role, s.Provider, s.CSRFToken,
		s.CreatedAt.Unix(), s.LastSeenAt.Unix(), s.ExpiresAt.Unix(), s.IP, s.UserAgent)
	if err != nil {
		return fmt.Errorf("store: create session: %w", err)
	}
	return nil
}

// TouchSession returns the session for token if it is neither expired nor
// idle for longer than idle, and records activity. Ended sessions are deleted.
func (st *Store) TouchSession(ctx context.Context, token string, now time.Time, idle time.Duration) (*Session, error) {
	return st.session(ctx, token, now, idle, true)
}

// PeekSession is TouchSession without recording activity: long-lived
// connections (event streams) must not keep an idle session alive.
func (st *Store) PeekSession(ctx context.Context, token string, now time.Time, idle time.Duration) (*Session, error) {
	return st.session(ctx, token, now, idle, false)
}

func (st *Store) session(ctx context.Context, token string, now time.Time, idle time.Duration, touch bool) (*Session, error) {
	id := HashToken(token)
	var s Session
	var created, seen, expires int64
	err := st.db.QueryRowContext(ctx, `SELECT id_hash, username, display_name, role, provider, csrf_token,
		created_at, last_seen_at, expires_at, ip, user_agent FROM sessions WHERE id_hash = ?`, id).
		Scan(&s.IDHash, &s.Username, &s.DisplayName, &s.Role, &s.Provider, &s.CSRFToken,
			&created, &seen, &expires, &s.IP, &s.UserAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, fmt.Errorf("store: load session: %w", err)
	}
	s.CreatedAt, s.LastSeenAt, s.ExpiresAt = time.Unix(created, 0), time.Unix(seen, 0), time.Unix(expires, 0)

	if !now.Before(s.ExpiresAt) || now.Sub(s.LastSeenAt) >= idle {
		_, _ = st.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, id)
		return nil, ErrNoSession
	}
	// Write at most once a minute per session to keep the database quiet.
	if touch && now.Sub(s.LastSeenAt) >= time.Minute {
		if _, err := st.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id_hash = ?`, now.Unix(), id); err != nil {
			return nil, fmt.Errorf("store: touch session: %w", err)
		}
		s.LastSeenAt = now
	}
	return &s, nil
}

// DeleteSession ends the session for token (logout).
func (st *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := st.db.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, HashToken(token))
	return err
}

// PurgeSessions deletes sessions that have expired or been idle too long.
func (st *Store) PurgeSessions(ctx context.Context, now time.Time, idle time.Duration) (int64, error) {
	r, err := st.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ? OR last_seen_at <= ?`,
		now.Unix(), now.Add(-idle).Unix())
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
