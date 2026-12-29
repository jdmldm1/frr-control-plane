package agent

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

const maxBuckets = 300

func readRows[T any](db *sql.DB, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func bucketMillis(span time.Duration) int64 {
	return max(span.Milliseconds()/maxBuckets, 1000)
}

func (h *HistoryDB) LinkHistory(id string, span time.Duration) ([]LinkSample, error) {
	b := bucketMillis(span)
	return readRows(h.db, func(r *sql.Rows) (s LinkSample, err error) {
		var t int64
		var state int
		err = r.Scan(&t, &state, &s.LatencyMs, &s.OneWayMs, &s.JitterMs, &s.LossPct, &s.ThroughputBps)
		s.Time, s.State = time.UnixMilli(t).UTC(), stateNames[min(max(state, 0), 2)]
		return
	}, `SELECT (t/?)*? AS b, max(state), avg(latency), avg(oneway), avg(jitter), avg(loss), avg(thr)
		FROM link_samples WHERE link = ? AND t >= ? GROUP BY b ORDER BY b`, b, b, id, time.Now().Add(-span).UnixMilli())
}

func (h *HistoryDB) NodeHistory(id string, span time.Duration) ([]NodeSample, error) {
	b := bucketMillis(span)
	return readRows(h.db, func(r *sql.Rows) (s NodeSample, err error) {
		var t int64
		err = r.Scan(&t, &s.Health, &s.RouteCount, &s.LatencyMs)
		s.Time = time.UnixMilli(t).UTC()
		return
	}, `SELECT (t/?)*? AS b, avg(health), CAST(avg(routes) AS INTEGER), avg(latency)
		FROM node_samples WHERE node = ? AND t >= ? GROUP BY b ORDER BY b`, b, b, id, time.Now().Add(-span).UnixMilli())
}

func scanEvent(r *sql.Rows) (e Event, err error) {
	var ms int64
	err = r.Scan(&e.ID, &ms, &e.Subject, &e.Kind, &e.Type, &e.Severity, &e.Details)
	e.Time = time.UnixMilli(ms).UTC()
	return
}

func (h *HistoryDB) RecentEvents(limit int) ([]Event, error) {
	return readRows(h.db, scanEvent, `SELECT id, t, subject, kind, type, severity, details FROM
		(SELECT * FROM events ORDER BY id DESC LIMIT ?) ORDER BY id`, limit)
}

func (h *HistoryDB) EventsUntil(t time.Time, limit int) ([]Event, error) {
	return readRows(h.db, scanEvent, `SELECT id, t, subject, kind, type, severity, details FROM events
		WHERE t <= ? ORDER BY id DESC LIMIT ?`, t.UnixMilli(), limit)
}

func (h *HistoryDB) loadConfigs() ([]ConfigVersion, error) {
	return readRows(h.db, func(r *sql.Rows) (v ConfigVersion, err error) {
		var t int64
		err = r.Scan(&v.ID, &t, &v.Hash, &v.Added, &v.Removed, &v.Text)
		v.Time = time.UnixMilli(t).UTC()
		return
	}, `SELECT id, t, hash, added, removed, text FROM
		(SELECT * FROM config_versions ORDER BY id DESC LIMIT ?) ORDER BY id`, maxConfigVersions)
}

func (h *HistoryDB) loadIncidents() ([]*Incident, error) {
	raw, err := readRows(h.db, func(r *sql.Rows) (data string, err error) {
		err = r.Scan(&data)
		return
	}, `SELECT data FROM (SELECT * FROM incidents ORDER BY id DESC LIMIT ?) ORDER BY id`, maxIncidents)
	var out []*Incident
	for _, data := range raw {
		var inc Incident
		if json.Unmarshal([]byte(data), &inc) == nil {
			out = append(out, &inc)
		}
	}
	return out, err
}

func (h *HistoryDB) FrameTimes(from, to time.Time) ([]int64, error) {
	return readRows(h.db, func(r *sql.Rows) (t int64, err error) {
		err = r.Scan(&t)
		return
	}, `SELECT t FROM topo_frames WHERE t BETWEEN ? AND ? ORDER BY t`, from.UnixMilli(), to.UnixMilli())
}

func (h *HistoryDB) FrameAt(t time.Time) (Topology, bool, error) {
	var packed []byte
	err := h.db.QueryRow(`SELECT data FROM topo_frames WHERE t <= ? ORDER BY t DESC LIMIT 1`, t.UnixMilli()).Scan(&packed)
	if err == sql.ErrNoRows {
		err = h.db.QueryRow(`SELECT data FROM topo_frames ORDER BY t LIMIT 1`).Scan(&packed)
	}
	if err == sql.ErrNoRows {
		return Topology{}, false, nil
	}
	if err != nil {
		return Topology{}, false, err
	}
	topo, err := unpackTopology(packed)
	return topo, err == nil, err
}

func (h *HistoryDB) SearchEvents(text string, limit int) ([]Event, error) {
	pattern := "%" + strings.NewReplacer(`\`, `\`, "%", `\%`, "_", `\_`).Replace(text) + "%"
	return readRows(h.db, scanEvent, `SELECT id, t, subject, kind, type, severity, details FROM events
		WHERE subject LIKE ? ESCAPE '\' OR details LIKE ? ESCAPE '\' ORDER BY id DESC LIMIT ?`, pattern, pattern, limit)
}
