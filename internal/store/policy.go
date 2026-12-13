package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Policy version sources.
const (
	PolicySourcePanel    = "panel"    // saved from the editor
	PolicySourceRestore  = "restore"  // an older version restored
	PolicySourceExternal = "external" // found in Headscale, changed outside the panel
)

// PolicyVersion is one stored policy. Policy is empty in listings.
type PolicyVersion struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Source string    `json:"source"`
	SHA256 string    `json:"sha256"`
	Size   int       `json:"size"`
	Note   string    `json:"note"`
	Policy string    `json:"policy,omitempty"`
}

// ErrNotFound is returned for a missing row.
var ErrNotFound = errors.New("store: not found")

// PolicyHash is the hex SHA-256 of a policy text.
func PolicyHash(policy string) string {
	h := sha256.Sum256([]byte(policy))
	return hex.EncodeToString(h[:])
}

// AddPolicyVersion stores a policy version.
func (st *Store) AddPolicyVersion(ctx context.Context, v PolicyVersion) (int64, error) {
	if v.At.IsZero() {
		v.At = time.Now()
	}
	res, err := st.db.ExecContext(ctx, `INSERT INTO policy_versions (at, actor, source, sha256, policy, note)
		VALUES (?,?,?,?,?,?)`, v.At.UnixMilli(), v.Actor, v.Source, PolicyHash(v.Policy), v.Policy, v.Note)
	if err != nil {
		return 0, fmt.Errorf("store: policy version: %w", err)
	}
	return res.LastInsertId()
}

// LatestPolicyHash returns the hash of the newest stored version, or "".
func (st *Store) LatestPolicyHash(ctx context.Context) (string, error) {
	var h string
	err := st.db.QueryRowContext(ctx, `SELECT sha256 FROM policy_versions ORDER BY id DESC LIMIT 1`).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: policy versions: %w", err)
	}
	return h, nil
}

// ListPolicyVersions returns versions newest first, without their text.
func (st *Store) ListPolicyVersions(ctx context.Context, limit int) ([]PolicyVersion, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := st.db.QueryContext(ctx, `SELECT id, at, actor, source, sha256, length(CAST(policy AS BLOB)), note
		FROM policy_versions ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: policy versions: %w", err)
	}
	defer rows.Close()
	out := []PolicyVersion{}
	for rows.Next() {
		var v PolicyVersion
		var at int64
		if err := rows.Scan(&v.ID, &at, &v.Actor, &v.Source, &v.SHA256, &v.Size, &v.Note); err != nil {
			return nil, fmt.Errorf("store: policy versions: %w", err)
		}
		v.At = time.UnixMilli(at).UTC()
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetPolicyVersion returns one version with its text.
func (st *Store) GetPolicyVersion(ctx context.Context, id int64) (PolicyVersion, error) {
	var v PolicyVersion
	var at int64
	err := st.db.QueryRowContext(ctx, `SELECT id, at, actor, source, sha256, policy, note FROM policy_versions WHERE id = ?`, id).
		Scan(&v.ID, &at, &v.Actor, &v.Source, &v.SHA256, &v.Policy, &v.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, fmt.Errorf("store: policy version: %w", err)
	}
	v.At = time.UnixMilli(at).UTC()
	v.Size = len(v.Policy)
	return v, nil
}
