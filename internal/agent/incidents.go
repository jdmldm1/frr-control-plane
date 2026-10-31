package agent

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// An Incident groups the events of one problem into a short story: what
// triggered it, how routing reacted, when it converged and when it ended.
type Incident struct {
	ID            int64          `json:"id"`
	Start         time.Time      `json:"start"`
	End           *time.Time     `json:"end,omitempty"`
	LastActivity  time.Time      `json:"lastActivity"`
	Status        string         `json:"status"` // active | ongoing | resolved
	Severity      string         `json:"severity"`
	Title         string         `json:"title"`
	Subjects      []string       `json:"subjects"` // links as "A–B" pairs, and node names
	Steps         []IncidentStep `json:"steps"`
	EventCount    int            `json:"eventCount"`
	RouteChanges  int            `json:"routeChanges"`
	ConvergenceMs *float64       `json:"convergenceMs,omitempty"`
}

// IncidentStep is one line of the story; repeats are folded into Count.
type IncidentStep struct {
	Time     time.Time `json:"t"`
	Severity string    `json:"severity"`
	Text     string    `json:"text"`
	Count    int       `json:"count,omitempty"`
}

const (
	incidentQuiet = 15 * time.Second // an incident is active until quiet this long
	maxIncidents  = 200
)

// triggers open an incident; other events only join one already open.
var incidentTriggers = map[string]bool{
	"link-state": true, "node-status": true, "bfd-change": true, "neighbor-change": true,
	"interface-change": true, "daemon-change": true, "config-change": true, "agent-start": true,
}

// pair turns a link id "a>b:proto" into an undirected "a–b" subject and the protocol.
func pair(id string) (string, string) {
	ends, proto, _ := strings.Cut(id, ":")
	a, b, _ := strings.Cut(ends, ">")
	if b < a {
		a, b = b, a
	}
	return a + "–" + b, proto
}

func incidentSubject(e Event) string {
	if e.Kind == "link" {
		p, _ := pair(e.Subject)
		return p
	}
	return e.Subject
}

func isTrigger(e Event) bool {
	if !incidentTriggers[e.Type] {
		return false
	}
	switch e.Type {
	case "agent-start", "config-change":
		return true
	}
	return e.Severity != "info" // recoveries and appearances only join
}

func newState(details string) string {
	_, after, ok := strings.Cut(details, "-> ")
	if !ok {
		return details
	}
	st, _, _ := strings.Cut(after, " ")
	return st
}

func incidentTitle(e Event) string {
	switch e.Type {
	case "link-state":
		p, proto := pair(e.Subject)
		t := fmt.Sprintf("Link %s (%s) %s", p, proto, newState(e.Details))
		if _, reason, ok := strings.Cut(e.Details, "("); ok {
			t += ": " + strings.TrimSuffix(reason, ")")
		}
		return t
	case "node-status":
		st := newState(e.Details)
		if st == StatusDown {
			st = "unreachable"
		}
		return e.Subject + " " + st
	case "config-change":
		return "Config change on " + e.Subject
	case "agent-start":
		return "Agent started"
	}
	return stepText(e)
}

func stepText(e Event) string {
	if e.Kind == "link" {
		p, proto := pair(e.Subject)
		return fmt.Sprintf("%s (%s): %s", p, proto, e.Details)
	}
	if e.Subject == "" {
		return e.Details
	}
	return e.Subject + ": " + e.Details
}

// observeIncident files an event into the current incident, an unresolved
// one about the same subject, or a new one if the event is a trigger.
func (s *Store) observeIncident(e Event) {
	if e.Type == "link-discovered" || e.Type == "history-error" {
		return
	}
	subj := incidentSubject(e)
	var inc *Incident
	if n := len(s.incidents); n > 0 {
		cur := s.incidents[n-1]
		// Startup noise never absorbs a real problem: that gets its own incident.
		startup := cur.Title == "Agent started" && isTrigger(e) && e.Type != "agent-start"
		// A config change is a deliberate action: it always starts its own story.
		startup = startup || e.Type == "config-change"
		if cur.Status == "active" && e.Time.Sub(cur.LastActivity) <= incidentQuiet && !startup {
			inc = cur
		}
	}
	if inc == nil && subj != "" {
		for i := len(s.incidents) - 1; i >= 0; i-- {
			if c := s.incidents[i]; c.Status != "resolved" && contains(c.Subjects, subj) {
				inc = c
				break
			}
		}
	}
	if inc == nil {
		if !isTrigger(e) {
			return
		}
		s.nextIncident++
		inc = &Incident{ID: s.nextIncident, Start: e.Time, Severity: "info", Title: incidentTitle(e), Subjects: []string{}}
		s.incidents = append(s.incidents, inc)
		if len(s.incidents) > maxIncidents {
			s.incidents = s.incidents[len(s.incidents)-maxIncidents:]
		}
	}
	inc.LastActivity, inc.Status, inc.End = e.Time, "active", nil
	inc.EventCount++
	if subj != "" && subj != s.self && !contains(inc.Subjects, subj) {
		inc.Subjects = append(inc.Subjects, subj)
	}
	if severityRank[e.Severity] > severityRank[inc.Severity] {
		inc.Severity = e.Severity
	}
	switch e.Type {
	case "route-added", "route-removed", "route-changed":
		inc.RouteChanges++
		for i := len(inc.Steps) - 1; i >= 0; i-- {
			if strings.HasSuffix(inc.Steps[i].Text, "route changes") || strings.HasSuffix(inc.Steps[i].Text, "route change") {
				inc.Steps[i].Count++
				inc.Steps[i].Text = plural(inc.Steps[i].Count, "route change")
				s.dirtyIncidents[inc.ID] = true
				return
			}
		}
		inc.Steps = append(inc.Steps, IncidentStep{Time: e.Time, Severity: "info", Text: plural(1, "route change"), Count: 1})
	case "convergence":
		inc.ConvergenceMs = s.conv.lastMs
		inc.Steps = append(inc.Steps, IncidentStep{Time: e.Time, Severity: "info", Text: e.Details})
	default:
		text := stepText(e)
		// Both directions of a link usually change together: fold them.
		for i := len(inc.Steps) - 1; i >= 0 && e.Time.Sub(inc.Steps[i].Time) < 3*time.Second; i-- {
			if inc.Steps[i].Text == text {
				inc.Steps[i].Count++
				s.dirtyIncidents[inc.ID] = true
				return
			}
		}
		inc.Steps = append(inc.Steps, IncidentStep{Time: e.Time, Severity: e.Severity, Text: text, Count: 1})
	}
	s.dirtyIncidents[inc.ID] = true
}

// updateIncidents settles incidents that went quiet: resolved when all their
// links are up and their nodes reachable again, else ongoing.
func (s *Store) updateIncidents(now time.Time, links []LinkView, nodes []NodeView) {
	for _, inc := range s.incidents {
		if inc.Status == "resolved" || now.Sub(inc.LastActivity) < incidentQuiet {
			continue
		}
		healthy := true
		for _, subj := range inc.Subjects {
			for _, l := range links {
				if p, _ := pair(l.ID); p == subj && l.State != StateUp {
					healthy = false
				}
			}
			for _, n := range nodes {
				if n.ID == subj && !n.Self && (n.Status == StatusDown || n.Status == StatusDegraded) {
					healthy = false
				}
			}
		}
		status := "ongoing"
		if healthy {
			status = "resolved"
			end := inc.LastActivity
			inc.End = &end
		}
		if status != inc.Status {
			inc.Status = status
			s.dirtyIncidents[inc.ID] = true
		}
	}
}

// Incidents returns up to limit incidents, newest first.
func (s *Store) Incidents(limit int) []Incident {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Incident{}
	for i := len(s.incidents) - 1; i >= 0 && len(out) < limit; i-- {
		inc := *s.incidents[i]
		inc.Steps = append([]IncidentStep(nil), inc.Steps...)
		out = append(out, inc)
	}
	return out
}

func (s *Store) dirtyIncidentList() []*Incident {
	var out []*Incident
	for _, inc := range s.incidents {
		if s.dirtyIncidents[inc.ID] {
			out = append(out, inc)
		}
	}
	clear(s.dirtyIncidents)
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
