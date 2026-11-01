package agent

import (
	"strings"
	"time"
)

type ConfigChange struct {
	Version int64      `json:"version"`
	Time    time.Time  `json:"time"`
	Lines   []DiffLine `json:"lines"`
}

type Changes struct {
	Since   time.Time      `json:"since"`
	Events  []Event        `json:"events"`
	Configs []ConfigChange `json:"configs"`
}

var routeChangeTypes = map[string]bool{
	"route-added": true, "route-removed": true, "route-changed": true,
	"neighbor-change": true, "bfd-change": true, "interface-change": true,
}

func mentionsAny(text string, keywords []string) bool {
	for _, k := range keywords {
		if k != "" && strings.Contains(text, k) {
			return true
		}
	}
	return false
}

func (s *Store) keywordsFor(kind, id string) []string {
	switch kind {
	case "node":
		for _, n := range s.topo.Nodes {
			if n.ID == id {
				return []string{n.RouterID, n.Loopback6}
			}
		}
	case "link":
		for _, l := range s.topo.Links {
			if l.ID == id {
				return []string{l.PeerAddress, l.Interface, l.Source, l.Target}
			}
		}
	}
	return nil
}

func concerns(e Event, kind, id string, keywords []string) bool {
	switch {
	case e.Type == "config-change":
		return true
	case kind == "link" && e.Kind == "link":
		pair, _ := linkPair(id)
		eventPair, _ := linkPair(e.Subject)
		return pair == eventPair
	case kind == "node" && (e.Subject == id || e.Kind == "link" && linkTouches(e.Subject, id)):
		return true
	}
	return routeChangeTypes[e.Type] && mentionsAny(e.Details, keywords)
}

func (s *Store) configChangesSince(since time.Time) []ConfigChange {
	out := []ConfigChange{}
	for i := 1; i < len(s.configs); i++ {
		if v := s.configs[i]; !v.Time.Before(since) {
			lines := []DiffLine{}
			for _, l := range Diff(s.configs[i-1].Text, v.Text) {
				if l.Op != " " {
					lines = append(lines, l)
				}
			}
			out = append(out, ConfigChange{Version: v.ID, Time: v.Time, Lines: lines})
		}
	}
	return out
}

func (s *Store) Changes(kind, id string, since time.Time) Changes {
	s.mu.Lock()
	defer s.mu.Unlock()
	keywords := s.keywordsFor(kind, id)
	changes := Changes{Since: since, Events: []Event{}, Configs: s.configChangesSince(since)}
	for i := len(s.events) - 1; i >= 0; i-- {
		if e := s.events[i]; !e.Time.Before(since) && concerns(e, kind, id, keywords) {
			changes.Events = append(changes.Events, e)
		}
	}
	return changes
}
