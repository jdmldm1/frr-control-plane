package agent

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // pure Go, so the agent stays a static binary
)

// HistoryDB persists samples and events in SQLite so charts survive agent
// restarts and can cover hours or days instead of the in-memory window.
type HistoryDB struct {
	db        *sql.DB
	retention time.Duration
	lastPrune time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS link_samples (
	link TEXT NOT NULL, t INTEGER NOT NULL, state INTEGER NOT NULL,
	latency REAL, oneway REAL, jitter REAL, loss REAL, thr REAL NOT NULL);
CREATE INDEX IF NOT EXISTS link_samples_idx ON link_samples (link, t);
CREATE TABLE IF NOT EXISTS node_samples (
	node TEXT NOT NULL, t INTEGER NOT NULL, health REAL NOT NULL, routes INTEGER NOT NULL, latency REAL);
CREATE INDEX IF NOT EXISTS node_samples_idx ON node_samples (node, t);
CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY, t INTEGER NOT NULL, subject TEXT NOT NULL, kind TEXT NOT NULL,
	type TEXT NOT NULL, severity TEXT NOT NULL, details TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_t ON events (t);
`

// OpenHistory opens (or creates) the database at path.
func OpenHistory(path string, retention time.Duration) (*HistoryDB, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("history schema: %w", err)
	}
	return &HistoryDB{db: db, retention: retention}, nil
}

func (h *HistoryDB) Close() error { return h.db.Close() }

var stateNum = map[string]int{StateUp: 0, StateDegraded: 1, StateDown: 2}
var numState = []string{StateUp, StateDegraded, StateDown}

// write stores one recompute's samples and new events in a single transaction.
func (h *HistoryDB) write(now time.Time, nodes []NodeSampleRow, links []LinkSampleRow, events []Event) error {
	tx, err := h.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := now.UnixMilli()
	for _, n := range nodes {
		if _, err := tx.Exec(`INSERT INTO node_samples VALUES (?,?,?,?,?)`, n.Node, t, n.Health, n.RouteCount, n.LatencyMs); err != nil {
			return err
		}
	}
	for _, l := range links {
		if _, err := tx.Exec(`INSERT INTO link_samples VALUES (?,?,?,?,?,?,?,?)`, l.Link, t, stateNum[l.State],
			l.LatencyMs, l.OneWayMs, l.JitterMs, l.LossPct, l.ThroughputBps); err != nil {
			return err
		}
	}
	for _, e := range events {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO events VALUES (?,?,?,?,?,?,?)`, e.ID, e.Time.UnixMilli(),
			e.Subject, e.Kind, e.Type, e.Severity, e.Details); err != nil {
			return err
		}
	}
	if now.Sub(h.lastPrune) > 5*time.Minute {
		h.lastPrune = now
		cut := now.Add(-h.retention).UnixMilli()
		for _, q := range []string{`DELETE FROM link_samples WHERE t < ?`, `DELETE FROM node_samples WHERE t < ?`, `DELETE FROM events WHERE t < ?`} {
			if _, err := tx.Exec(q, cut); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// NodeSampleRow and LinkSampleRow are history rows keyed by node or link.
type NodeSampleRow struct {
	Node string
	NodeSample
}

type LinkSampleRow struct {
	Link string
	LinkSample
}

// bucket picks a bucket size giving at most ~300 points over span.
func bucket(span time.Duration) int64 {
	b := span.Milliseconds() / 300
	return max(b, 1000)
}

// LinkHistory returns bucketed samples for a link over the last span: means
// of the measurements and the worst state in each bucket.
func (h *HistoryDB) LinkHistory(id string, span time.Duration) ([]LinkSample, error) {
	b := bucket(span)
	rows, err := h.db.Query(`SELECT (t/?)*? AS b, max(state), avg(latency), avg(oneway), avg(jitter), avg(loss), avg(thr)
		FROM link_samples WHERE link = ? AND t >= ? GROUP BY b ORDER BY b`, b, b, id, time.Now().Add(-span).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LinkSample{}
	for rows.Next() {
		var t int64
		var st int
		var s LinkSample
		if err := rows.Scan(&t, &st, &s.LatencyMs, &s.OneWayMs, &s.JitterMs, &s.LossPct, &s.ThroughputBps); err != nil {
			return nil, err
		}
		s.Time, s.State = time.UnixMilli(t).UTC(), numState[min(max(st, 0), 2)]
		out = append(out, s)
	}
	return out, rows.Err()
}

// NodeHistory returns bucketed samples for a node over the last span.
func (h *HistoryDB) NodeHistory(id string, span time.Duration) ([]NodeSample, error) {
	b := bucket(span)
	rows, err := h.db.Query(`SELECT (t/?)*? AS b, avg(health), CAST(avg(routes) AS INTEGER), avg(latency)
		FROM node_samples WHERE node = ? AND t >= ? GROUP BY b ORDER BY b`, b, b, id, time.Now().Add(-span).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NodeSample{}
	for rows.Next() {
		var t int64
		var s NodeSample
		if err := rows.Scan(&t, &s.Health, &s.RouteCount, &s.LatencyMs); err != nil {
			return nil, err
		}
		s.Time = time.UnixMilli(t).UTC()
		out = append(out, s)
	}
	return out, rows.Err()
}

// RecentEvents loads the newest events, oldest first, to seed the log on start.
func (h *HistoryDB) RecentEvents(limit int) ([]Event, error) {
	rows, err := h.db.Query(`SELECT id, t, subject, kind, type, severity, details FROM
		(SELECT * FROM events ORDER BY id DESC LIMIT ?) ORDER BY id`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var t int64
		if err := rows.Scan(&e.ID, &t, &e.Subject, &e.Kind, &e.Type, &e.Severity, &e.Details); err != nil {
			return nil, err
		}
		e.Time = time.UnixMilli(t).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}
