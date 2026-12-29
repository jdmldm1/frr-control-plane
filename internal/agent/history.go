package agent

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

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
CREATE TABLE IF NOT EXISTS config_versions (
	id INTEGER PRIMARY KEY, t INTEGER NOT NULL, hash TEXT NOT NULL,
	added INTEGER NOT NULL, removed INTEGER NOT NULL, text TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS incidents (id INTEGER PRIMARY KEY, start INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS topo_frames (t INTEGER PRIMARY KEY, data BLOB NOT NULL);
`

const (
	pruneEvery       = 5 * time.Minute
	defaultFrameKeep = 6 * time.Hour
)

var (
	stateNumbers = map[string]int{StateUp: 0, StateDegraded: 1, StateDown: 2}
	stateNames   = []string{StateUp, StateDegraded, StateDown}
)

type HistoryDB struct {
	db              *sql.DB
	retention       time.Duration
	ReplayRetention time.Duration
	lastPrune       time.Time
}

type NodeSampleRow struct {
	Node string
	NodeSample
}

type LinkSampleRow struct {
	Link string
	LinkSample
}

func OpenHistory(path string, retention time.Duration) (*HistoryDB, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("history schema: %w", err)
	}
	return &HistoryDB{db: db, retention: retention, ReplayRetention: defaultFrameKeep}, nil
}

func (h *HistoryDB) Close() error { return h.db.Close() }

func (h *HistoryDB) write(now time.Time, nodes []NodeSampleRow, links []LinkSampleRow, events []Event, incidents []*Incident, topo *Topology) error {
	tx, err := h.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var failed error
	exec := func(query string, args ...any) {
		if failed == nil {
			_, failed = tx.Exec(query, args...)
		}
	}

	t := now.UnixMilli()
	for _, n := range nodes {
		exec(`INSERT INTO node_samples VALUES (?,?,?,?,?)`, n.Node, t, n.Health, n.RouteCount, n.LatencyMs)
	}
	for _, l := range links {
		exec(`INSERT INTO link_samples VALUES (?,?,?,?,?,?,?,?)`, l.Link, t, stateNumbers[l.State],
			l.LatencyMs, l.OneWayMs, l.JitterMs, l.LossPct, l.ThroughputBps)
	}
	for _, e := range events {
		exec(`INSERT OR REPLACE INTO events VALUES (?,?,?,?,?,?,?)`, e.ID, e.Time.UnixMilli(),
			e.Subject, e.Kind, e.Type, e.Severity, e.Details)
	}
	for _, inc := range incidents {
		data, _ := json.Marshal(inc)
		exec(`INSERT OR REPLACE INTO incidents VALUES (?,?,?)`, inc.ID, inc.Start.UnixMilli(), string(data))
	}
	if topo != nil {
		if packed, err := packTopology(*topo); err == nil {
			exec(`INSERT OR REPLACE INTO topo_frames VALUES (?,?)`, t, packed)
		}
	}
	if now.Sub(h.lastPrune) > pruneEvery {
		h.lastPrune = now
		old := now.Add(-h.retention).UnixMilli()
		exec(`DELETE FROM link_samples WHERE t < ?`, old)
		exec(`DELETE FROM node_samples WHERE t < ?`, old)
		exec(`DELETE FROM events WHERE t < ?`, old)
		exec(`DELETE FROM topo_frames WHERE t < ?`, now.Add(-h.ReplayRetention).UnixMilli())
		exec(`DELETE FROM config_versions WHERE id NOT IN (SELECT id FROM config_versions ORDER BY id DESC LIMIT ?)`, maxConfigVersions)
	}
	if failed != nil {
		return failed
	}
	return tx.Commit()
}

const baselineKey = "baseline"

func (h *HistoryDB) saveMeta(key, value string) error {
	_, err := h.db.Exec(`INSERT OR REPLACE INTO meta VALUES (?,?)`, key, value)
	return err
}

func (h *HistoryDB) loadMeta(key string) string {
	var value string
	_ = h.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	return value
}

func (h *HistoryDB) saveConfig(v ConfigVersion) error {
	_, err := h.db.Exec(`INSERT OR REPLACE INTO config_versions VALUES (?,?,?,?,?,?)`,
		v.ID, v.Time.UnixMilli(), v.Hash, v.Added, v.Removed, v.Text)
	return err
}

func packTopology(t Topology) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(t); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unpackTopology(b []byte) (Topology, error) {
	var t Topology
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return t, err
	}
	defer func() { _ = zr.Close() }()
	err = json.NewDecoder(zr).Decode(&t)
	return t, err
}
