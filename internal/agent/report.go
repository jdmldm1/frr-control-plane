package agent

import (
	"fmt"
	"strings"
	"time"
)

const reportTimeFormat = "2006-01-02 15:04:05 MST"

func (s *Store) StateReport() string {
	topo := s.Topology()
	hints := s.Hints()
	var b strings.Builder
	fmt.Fprintf(&b, "# Network state as seen by %s\n\nGenerated %s", topo.Self, topo.GeneratedAt.Format(reportTimeFormat))
	if topo.FRRVersion != "" {
		fmt.Fprintf(&b, " · FRR %s", topo.FRRVersion)
	}
	b.WriteString("\n\n## Routers\n\n| Router | Status | Known via | Route | Latency |\n| --- | --- | --- | --- | --- |\n")
	for _, n := range topo.Nodes {
		route := "–"
		if n.Route != nil {
			route = fmt.Sprintf("%s via %s", n.Route.Protocol, strings.Join(n.Route.Vias, ", "))
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", n.ID, n.Status, strings.Join(n.Sources, ", "), route, formatMs(n.ProbeLatency))
	}
	b.WriteString("\n## Links\n\n| Link | State | Known via | Latency | Loss |\n| --- | --- | --- | --- | --- |\n")
	for _, l := range topo.Links {
		fmt.Fprintf(&b, "| %s → %s (%s) | %s | %s | %s | %s |\n", l.Source, l.Target, l.Protocol, l.State, l.Seen, formatMs(l.LatencyMs), formatPct(l.LossPct))
	}
	if len(hints) > 0 {
		b.WriteString("\n## Hints\n\n")
		for _, h := range hints {
			fmt.Fprintf(&b, "- **%s**: %s\n", h.Subject, h.Message)
		}
	}
	b.WriteString("\n## Recent events\n\n")
	for _, e := range s.Events(30, "") {
		fmt.Fprintf(&b, "- %s `%s` %s: %s\n", e.Time.Format("15:04:05"), e.Severity, e.Subject, e.Details)
	}
	return b.String()
}

func (s *Store) IncidentReport(id int64) (string, bool) {
	for _, inc := range s.Incidents(maxIncidents) {
		if inc.ID != id {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# Incident %d: %s\n\n", inc.ID, inc.Title)
		fmt.Fprintf(&b, "- Node: %s\n- Severity: %s\n- Status: %s\n- Started: %s\n", s.Topology().Self, inc.Severity, inc.Status, inc.Start.Format(reportTimeFormat))
		if inc.End != nil {
			fmt.Fprintf(&b, "- Ended: %s (%s)\n", inc.End.Format(reportTimeFormat), inc.End.Sub(inc.Start).Round(time.Second))
		}
		if inc.ConvergenceMs != nil {
			fmt.Fprintf(&b, "- Routing converged in %.0f ms\n", *inc.ConvergenceMs)
		}
		fmt.Fprintf(&b, "- Affected: %s\n\n## Timeline\n\n", strings.Join(inc.Subjects, ", "))
		for _, step := range inc.Steps {
			count := ""
			if step.Count > 1 {
				count = fmt.Sprintf(" ×%d", step.Count)
			}
			fmt.Fprintf(&b, "- %s `%s` %s%s\n", step.Time.Format("15:04:05.000"), step.Severity, step.Text, count)
		}
		return b.String(), true
	}
	return "", false
}

func formatMs(ms *float64) string {
	if ms == nil {
		return "–"
	}
	return fmt.Sprintf("%.2f ms", *ms)
}

func formatPct(pct *float64) string {
	if pct == nil {
		return "–"
	}
	return fmt.Sprintf("%.0f%%", *pct)
}
