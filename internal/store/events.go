package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// NodeEvent is a change the poller saw on a node.
type NodeEvent struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	NodeID   uint64    `json:"node_id"`
	NodeName string    `json:"node_name"`
	User     string    `json:"user"`
	Type     string    `json:"type"`
	Old      string    `json:"old"`
	New      string    `json:"new"`
}

// AddNodeEvents stores events in one transaction and sets their IDs.
func (st *Store) AddNodeEvents(ctx context.Context, evs []NodeEvent) error {
	if len(evs) == 0 {
		return nil
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: events: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for i := range evs {
		e := &evs[i]
		res, err := tx.ExecContext(ctx, `INSERT INTO node_events (at, node_id, node_name, user, type, old, new)
			VALUES (?,?,?,?,?,?,?)`, e.At.UnixMilli(), e.NodeID, e.NodeName, e.User, e.Type, e.Old, e.New)
		if err != nil {
			return fmt.Errorf("store: events: %w", err)
		}
		e.ID, _ = res.LastInsertId()
	}
	return tx.Commit()
}

// EventQuery filters ListNodeEvents.
type EventQuery struct {
	NodeID   uint64   // 0 = all nodes
	Types    []string // empty = all types
	BeforeID int64    // paging: only older entries
	Limit    int      // default 100, max 1000
}

// ListNodeEvents returns events newest first.
func (st *Store) ListNodeEvents(ctx context.Context, q EventQuery) ([]NodeEvent, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	where := []string{"1=1"}
	args := []any{}
	if q.NodeID != 0 {
		where = append(where, "node_id = ?")
		args = append(args, q.NodeID)
	}
	if len(q.Types) > 0 {
		where = append(where, "type IN (?"+strings.Repeat(",?", len(q.Types)-1)+")")
		for _, t := range q.Types {
			args = append(args, t)
		}
	}
	if q.BeforeID > 0 {
		where = append(where, "id < ?")
		args = append(args, q.BeforeID)
	}
	args = append(args, q.Limit)
	rows, err := st.db.QueryContext(ctx, `SELECT id, at, node_id, node_name, user, type, old, new FROM node_events
		WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: events: %w", err)
	}
	defer rows.Close()
	out := []NodeEvent{}
	for rows.Next() {
		var e NodeEvent
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.NodeID, &e.NodeName, &e.User, &e.Type, &e.Old, &e.New); err != nil {
			return nil, fmt.Errorf("store: events: %w", err)
		}
		e.At = time.UnixMilli(at).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// PurgeNodeEvents deletes events older than before.
func (st *Store) PurgeNodeEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := st.db.ExecContext(ctx, `DELETE FROM node_events WHERE at < ?`, before.UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("store: purge events: %w", err)
	}
	return res.RowsAffected()
}

// NodeStates returns the poller's last saved state per node (JSON).
func (st *Store) NodeStates(ctx context.Context) (map[uint64]string, error) {
	rows, err := st.db.QueryContext(ctx, `SELECT node_id, state FROM node_state`)
	if err != nil {
		return nil, fmt.Errorf("store: node state: %w", err)
	}
	defer rows.Close()
	out := map[uint64]string{}
	for rows.Next() {
		var id uint64
		var s string
		if err := rows.Scan(&id, &s); err != nil {
			return nil, fmt.Errorf("store: node state: %w", err)
		}
		out[id] = s
	}
	return out, rows.Err()
}

// SaveNodeStates replaces the saved states.
func (st *Store) SaveNodeStates(ctx context.Context, states map[uint64]string, now time.Time) error {
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: node state: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM node_state`); err != nil {
		return fmt.Errorf("store: node state: %w", err)
	}
	for id, s := range states {
		if _, err := tx.ExecContext(ctx, `INSERT INTO node_state (node_id, state, updated_at) VALUES (?,?,?)`, id, s, now.Unix()); err != nil {
			return fmt.Errorf("store: node state: %w", err)
		}
	}
	return tx.Commit()
}
