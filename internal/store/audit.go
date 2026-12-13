package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// AuditEntry is one line of the audit log.
type AuditEntry struct {
	ID     int64           `json:"id"`
	At     time.Time       `json:"at"`
	Actor  string          `json:"actor"`
	Role   string          `json:"role"`
	Action string          `json:"action"`
	Target string          `json:"target"`
	Result string          `json:"result"`
	Detail json.RawMessage `json:"detail"`
	IP     string          `json:"ip"`
}

// Audit results.
const (
	ResultOK     = "ok"
	ResultDenied = "denied"
	ResultFailed = "failed"
	ResultError  = "error"
)

// Audit appends an entry. detail is marshalled to JSON; it must never contain
// secrets (passwords, keys, tokens).
func (st *Store) Audit(ctx context.Context, e AuditEntry, detail any) error {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	d := []byte("{}")
	if detail != nil {
		var err error
		if d, err = json.Marshal(detail); err != nil {
			return fmt.Errorf("store: audit detail: %w", err)
		}
	}
	_, err := st.db.ExecContext(ctx, `INSERT INTO audit_log (at, actor, role, action, target, result, detail, ip)
		VALUES (?,?,?,?,?,?,?,?)`, e.At.UnixMilli(), e.Actor, e.Role, e.Action, e.Target, e.Result, string(d), e.IP)
	if err != nil {
		return fmt.Errorf("store: audit: %w", err)
	}
	return nil
}

// AuditQuery filters ListAudit.
type AuditQuery struct {
	// BeforeID pages backwards: only entries with a smaller ID. 0 = newest.
	BeforeID int64
	// Limit caps the result (default 100, max 500).
	Limit int
	// Action, Actor filter exactly when non-empty.
	Action string
	Actor  string
}

// ListAudit returns entries newest first.
func (st *Store) ListAudit(ctx context.Context, q AuditQuery) ([]AuditEntry, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	sqlq := `SELECT id, at, actor, role, action, target, result, detail, ip FROM audit_log WHERE 1=1`
	var args []any
	if q.BeforeID > 0 {
		sqlq += ` AND id < ?`
		args = append(args, q.BeforeID)
	}
	if q.Action != "" {
		sqlq += ` AND action = ?`
		args = append(args, q.Action)
	}
	if q.Actor != "" {
		sqlq += ` AND actor = ? COLLATE NOCASE`
		args = append(args, q.Actor)
	}
	sqlq += ` ORDER BY id DESC LIMIT ?`
	args = append(args, q.Limit)

	rows, err := st.db.QueryContext(ctx, sqlq, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list audit: %w", err)
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var at int64
		var detail string
		if err := rows.Scan(&e.ID, &at, &e.Actor, &e.Role, &e.Action, &e.Target, &e.Result, &detail, &e.IP); err != nil {
			return nil, err
		}
		e.At = time.UnixMilli(at).UTC()
		e.Detail = json.RawMessage(detail)
		out = append(out, e)
	}
	return out, rows.Err()
}
