package agent

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDiff(t *testing.T) {
	d := Diff("a\nb\nc", "a\nB\nc\nd")
	var got []string
	for _, l := range d {
		got = append(got, l.Op+l.Text)
	}
	if strings.Join(got, ",") != " a,-b,+B, c,+d" {
		t.Fatalf("diff = %q", got)
	}
}

func TestConfigHistoryAndIncident(t *testing.T) {
	s, sim, c := newSimAgent(t)
	sim.tick(c)
	if vs := s.ConfigVersions(); len(vs) != 1 {
		t.Fatalf("baseline versions = %+v", vs)
	}

	sim.links[0].cost = 100
	sim.tick(c)
	vs := s.ConfigVersions()
	if len(vs) != 2 || vs[0].Added != 1 || vs[0].Removed != 1 || vs[0].Text != "" {
		t.Fatalf("versions = %+v", vs)
	}
	a, _ := s.ConfigVersion(vs[1].ID)
	b, _ := s.ConfigVersion(0)
	var changed []string
	for _, l := range Diff(a.Text, b.Text) {
		if l.Op != " " {
			changed = append(changed, l.Op+strings.TrimSpace(l.Text))
		}
	}
	if strings.Join(changed, ",") != "-ip ospf cost 10,+ip ospf cost 100" {
		t.Fatalf("config diff = %q", changed)
	}

	incs := s.Incidents(10)
	var inc *Incident
	for i := range incs {
		if strings.HasPrefix(incs[i].Title, "Config change") {
			inc = &incs[i]
		}
	}
	if inc == nil || inc.RouteChanges == 0 || inc.Status != "active" {
		t.Fatalf("incidents = %+v", incs)
	}
}

func TestIncidentLifecycle(t *testing.T) {
	s, sim, c := newSimAgent(t)
	for range 10 {
		sim.tick(c)
	}
	sim.links[0].down = true
	for range 3 {
		sim.tick(c)
	}
	inc := s.Incidents(1)[0]
	if inc.Title != "frr-nyc: interface eth1 went down" || inc.Severity != "error" || inc.Status != "active" ||
		!contains(inc.Subjects, "10.255.0.2–frr-nyc") || inc.RouteChanges == 0 {
		t.Fatalf("incident = %+v", inc)
	}

	folded := false
	for _, st := range inc.Steps {
		if strings.Contains(st.Text, "10.255.0.2–frr-nyc (ospf): up -> down") && st.Count == 2 {
			folded = true
		}
	}
	if !folded {
		t.Fatalf("steps = %+v", inc.Steps)
	}

	for range 15 {
		sim.tick(c)
	}
	if st := s.Incidents(1)[0].Status; st != "ongoing" {
		t.Fatalf("status while down = %s", st)
	}

	sim.links[0].down = false
	for range 20 {
		sim.tick(c)
	}
	inc = s.Incidents(1)[0]
	if inc.Status != "resolved" || inc.End == nil || !strings.Contains(stepsText(inc), "down -> up") {
		t.Fatalf("after recovery = %+v", inc)
	}
	if s.Topology().OpenIncidents != 0 {
		t.Fatalf("open incidents = %d", s.Topology().OpenIncidents)
	}
}

func stepsText(inc Incident) string {
	var b strings.Builder
	for _, st := range inc.Steps {
		b.WriteString(st.Text + "\n")
	}
	return b.String()
}

func TestReplayInMemory(t *testing.T) {
	s, sim, c := newSimAgent(t)
	sim.tick(c)
	before := c.t
	sim.links[0].down = true
	sim.tick(c)
	sim.tick(c)
	frames := s.ReplayFrames(before.Add(-time.Minute), c.t)
	if len(frames) != 3 {
		t.Fatalf("frames = %v", frames)
	}
	old, ok := s.ReplayAt(before)
	if !ok || linkByID(old, "frr-nyc>10.255.0.2:ospf").State != StateUp {
		t.Fatalf("replay at %s: %+v", before, linkByID(old, "frr-nyc>10.255.0.2:ospf"))
	}
	if now, _ := s.ReplayAt(c.t); linkByID(now, "frr-nyc>10.255.0.2:ospf").State != StateDown {
		t.Fatal("latest frame should show the link down")
	}
	if evs := s.EventsUntil(before, 100); len(evs) == 0 || evs[0].Time.After(before) {
		t.Fatalf("events until = %+v", evs)
	}
}

func TestSimTrace(t *testing.T) {
	s, sim, c := newSimAgent(t)
	s.UseTracer(sim.Trace)
	sim.tick(c)
	res, err := s.Trace(context.Background(), "10.255.0.5", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Matches || len(res.Flows) != 2 || !res.Flows[0].Reached || len(res.Paths) != 1 ||
		strings.Join(res.Paths[0], ">") != "frr-nyc>10.255.0.2>10.255.0.5" || res.Flows[0].Hops[0].Node != "10.255.0.2" {
		t.Fatalf("trace = %+v", res)
	}

}

func TestRemoteStatusHysteresis(t *testing.T) {
	s, sim, c := newSimAgent(t)
	for range 3 {
		sim.tick(c)
	}

	l := sim.links[6]
	for i := range 6 {
		l.extraLat, l.slowFrom = float64((i%2)*200), l.b
		sim.tick(c)
	}
	for _, e := range s.Events(200, "10.255.0.5") {
		if e.Type == "node-status" {
			t.Fatalf("flapping status reported: %s", e.Details)
		}
	}

	l.extraLat = 200
	sim.tick(c)
	sim.tick(c)
	if n := nodeByID(s.Topology(), "10.255.0.5"); n.Status != StatusDegraded {
		t.Fatalf("sea = %+v", n)
	}
}

func TestPlaceholderSelfIsNotRemembered(t *testing.T) {
	s := NewStore(DefaultConfig(), "frr-control-plane")
	now := time.Now()
	first := labSnapshotA(now)
	first.RouterID = ""
	s.Ingest(first)
	s.Ingest(labSnapshotA(now.Add(2 * time.Second)))
	for _, n := range s.Topology().Nodes {
		if n.ID == "self" {
			t.Fatalf("placeholder remembered as a router: %+v", n)
		}
	}
}
