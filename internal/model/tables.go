package model

import (
	"strings"
)

type SessionShape struct {
	State    string   `json:"state,omitempty"`
	Up       []string `json:"up,omitempty"`
	Peer     string   `json:"peer,omitempty"`
	RouterID string   `json:"routerId,omitempty"`
}

type Table struct {
	Protocol string        `json:"protocol"`
	Title    string        `json:"title"`
	Columns  []string      `json:"columns,omitempty"`
	Rows     [][]string    `json:"rows,omitempty"`
	Raw      string        `json:"raw,omitempty"`
	Session  *SessionShape `json:"session,omitempty"`
}

func (t Table) Column(name string) int {
	for i, c := range t.Columns {
		if c == name {
			return i
		}
	}
	return -1
}

type Session struct {
	Protocol string
	Key      string
	Peer     string
	RouterID string
	State    string
	Up       bool
}

// A trailing * matches any state with that prefix, e.g. "Full*" for Full/DR and Full/Backup.
func stateMatches(pattern, state string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
		return len(state) >= len(prefix) && strings.EqualFold(state[:len(prefix)], prefix)
	}
	return strings.EqualFold(pattern, state)
}

func (t Table) Sessions() []Session {
	if t.Session == nil {
		return nil
	}
	cell := func(row []string, column string) string {
		if i := t.Column(column); i >= 0 && column != "" {
			return row[i]
		}
		return ""
	}
	var out []Session
	for _, row := range t.Rows {
		s := Session{Protocol: t.Protocol, Peer: cell(row, t.Session.Peer), RouterID: cell(row, t.Session.RouterID), State: cell(row, t.Session.State)}
		if s.RouterID == "0.0.0.0" {
			s.RouterID = ""
		}
		s.Up = t.Session.State == ""
		for _, up := range t.Session.Up {
			s.Up = s.Up || stateMatches(up, s.State)
		}
		s.Key = strings.Join(row[:min(2, len(row))], "/")
		out = append(out, s)
	}
	return out
}
