package agent

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	incidentActive   = "active"
	incidentOngoing  = "ongoing"
	incidentResolved = "resolved"

	incidentQuiet = 15 * time.Second
	foldWindow    = 3 * time.Second
	maxIncidents  = 200
	routesStep    = "routes"
)

type Incident struct {
	ID            int64          `json:"id"`
	Start         time.Time      `json:"start"`
	End           *time.Time     `json:"end,omitempty"`
	LastActivity  time.Time      `json:"lastActivity"`
	Status        string         `json:"status"`
	Severity      string         `json:"severity"`
	Title         string         `json:"title"`
	Subjects      []string       `json:"subjects"`
	Steps         []IncidentStep `json:"steps"`
	EventCount    int            `json:"eventCount"`
	RouteChanges  int            `json:"routeChanges"`
	ConvergenceMs *float64       `json:"convergenceMs,omitempty"`
}

type IncidentStep struct {
	Time     time.Time `json:"t"`
	Severity string    `json:"severity"`
	Text     string    `json:"text"`
	Count    int       `json:"count,omitempty"`
	Kind     string    `json:"kind,omitempty"`
}

var triggerTypes = set([]string{
	"link-state", "node-status", "bfd-change", "neighbor-change",
	"interface-change", "daemon-change", "config-change", "agent-start",
})

func linkPair(id string) (pair, proto string) {
	ends, proto, _ := strings.Cut(id, ":")
	a, b, _ := strings.Cut(ends, ">")
	if b < a {
		a, b = b, a
	}
	return a + "–" + b, proto
}

func incidentSubject(e Event) string {
	if e.Kind == "link" {
		pair, _ := linkPair(e.Subject)
		return pair
	}
	return e.Subject
}

func isTrigger(e Event) bool {
	switch {
	case !triggerTypes[e.Type]:
		return false
	case e.Type == "agent-start" || e.Type == "config-change":
		return true
	}
	return e.Severity != "info"
}

func newState(details string) string {
	_, after, ok := strings.Cut(details, "-> ")
	if !ok {
		return details
	}
	state, _, _ := strings.Cut(after, " ")
	return state
}

func stepText(e Event) string {
	switch {
	case e.Kind == "link":
		pair, proto := linkPair(e.Subject)
		return fmt.Sprintf("%s (%s): %s", pair, proto, e.Details)
	case e.Subject == "":
		return e.Details
	}
	return e.Subject + ": " + e.Details
}

func incidentTitle(e Event) string {
	switch e.Type {
	case "link-state":
		pair, proto := linkPair(e.Subject)
		title := fmt.Sprintf("Link %s (%s) %s", pair, proto, newState(e.Details))
		if _, reason, ok := strings.Cut(e.Details, "("); ok {
			title += ": " + strings.TrimSuffix(reason, ")")
		}
		return title
	case "node-status":
		state := newState(e.Details)
		if state == StatusDown {
			state = "unreachable"
		}
		return e.Subject + " " + state
	case "config-change":
		return "Config change on " + e.Subject
	case "agent-start":
		return "Agent started"
	}
	return stepText(e)
}

func (s *Store) observeIncident(e Event) {
	if e.Type == "link-discovered" || e.Type == "history-error" {
		return
	}
	inc := s.incidentFor(e)
	if inc == nil {
		return
	}
	s.record(inc, e)
	s.dirtyIncidents[inc.ID] = true
}

func (s *Store) incidentFor(e Event) *Incident {
	if inc := s.currentIncident(e); inc != nil {
		return inc
	}
	if inc := s.unresolvedAbout(incidentSubject(e)); inc != nil {
		return inc
	}
	if !isTrigger(e) {
		return nil
	}
	s.nextIncident++
	inc := &Incident{ID: s.nextIncident, Start: e.Time, Severity: "info", Title: incidentTitle(e), Subjects: []string{}}
	s.incidents = append(s.incidents, inc)
	if len(s.incidents) > maxIncidents {
		s.incidents = s.incidents[len(s.incidents)-maxIncidents:]
	}
	return inc
}

func (s *Store) currentIncident(e Event) *Incident {
	if len(s.incidents) == 0 {
		return nil
	}
	cur := s.incidents[len(s.incidents)-1]
	// A config change is deliberate: it always starts its own incident.
	startsNew := e.Type == "config-change" || cur.Title == "Agent started" && e.Type != "agent-start" && isTrigger(e)
	if cur.Status == incidentActive && e.Time.Sub(cur.LastActivity) <= incidentQuiet && !startsNew {
		return cur
	}
	return nil
}

func (s *Store) unresolvedAbout(subject string) *Incident {
	if subject == "" {
		return nil
	}
	for i := len(s.incidents) - 1; i >= 0; i-- {
		if inc := s.incidents[i]; inc.Status != incidentResolved && contains(inc.Subjects, subject) {
			return inc
		}
	}
	return nil
}

func (s *Store) record(inc *Incident, e Event) {
	inc.LastActivity, inc.Status, inc.End = e.Time, incidentActive, nil
	inc.EventCount++
	if subject := incidentSubject(e); subject != "" && subject != s.self && !contains(inc.Subjects, subject) {
		inc.Subjects = append(inc.Subjects, subject)
	}
	if severityRank[e.Severity] > severityRank[inc.Severity] {
		inc.Severity = e.Severity
	}

	switch e.Type {
	case "route-added", "route-removed", "route-changed":
		inc.RouteChanges++
		foldRouteChange(inc, e.Time)
	case "convergence":
		inc.ConvergenceMs = s.conv.lastMs
		inc.Steps = append(inc.Steps, IncidentStep{Time: e.Time, Severity: "info", Text: e.Details})
	default:
		addStep(inc, e.Time, e.Severity, stepText(e))
	}
}

func foldRouteChange(inc *Incident, at time.Time) {
	for i := len(inc.Steps) - 1; i >= 0; i-- {
		if inc.Steps[i].Kind == routesStep {
			inc.Steps[i].Count++
			inc.Steps[i].Text = plural(inc.Steps[i].Count, "route change")
			return
		}
	}
	inc.Steps = append(inc.Steps, IncidentStep{Time: at, Severity: "info", Text: plural(1, "route change"), Count: 1, Kind: routesStep})
}

func addStep(inc *Incident, at time.Time, severity, text string) {
	for i := len(inc.Steps) - 1; i >= 0 && at.Sub(inc.Steps[i].Time) < foldWindow; i-- {
		if inc.Steps[i].Text == text {
			inc.Steps[i].Count++
			return
		}
	}
	inc.Steps = append(inc.Steps, IncidentStep{Time: at, Severity: severity, Text: text, Count: 1})
}

func (s *Store) subjectHealthy(subject string, links []LinkView, nodes []NodeView) bool {
	for _, l := range links {
		if pair, _ := linkPair(l.ID); pair == subject && l.State != StateUp {
			return false
		}
	}
	for _, n := range nodes {
		if n.ID == subject && !n.Self && (n.Status == StatusDown || n.Status == StatusDegraded) {
			return false
		}
	}
	return true
}

func (s *Store) updateIncidents(now time.Time, links []LinkView, nodes []NodeView) {
	for _, inc := range s.incidents {
		if inc.Status == incidentResolved || now.Sub(inc.LastActivity) < incidentQuiet {
			continue
		}
		status := incidentResolved
		for _, subject := range inc.Subjects {
			if !s.subjectHealthy(subject, links, nodes) {
				status = incidentOngoing
			}
		}
		if status == inc.Status {
			continue
		}
		inc.Status = status
		if status == incidentResolved {
			end := inc.LastActivity
			inc.End = &end
		}
		s.dirtyIncidents[inc.ID] = true
	}
}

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
