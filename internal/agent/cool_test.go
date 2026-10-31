package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"frr-metrics/internal/model"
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
	// Raise the OSPF cost of nyc-chi: the config changes and routing shifts.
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
	// The config change opens an incident that collects the reroute.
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
	for range 10 { // let startup settle into its own incident
		sim.tick(c)
	}
	sim.links[0].down = true // nyc-chi
	for range 3 {
		sim.tick(c)
	}
	inc := s.Incidents(1)[0]
	if inc.Title != "frr-nyc: interface eth1 went down" || inc.Severity != "error" || inc.Status != "active" ||
		!contains(inc.Subjects, "frr-chi–frr-nyc") || inc.RouteChanges == 0 {
		t.Fatalf("incident = %+v", inc)
	}
	// Both directions of the link went down together: one folded step.
	folded := false
	for _, st := range inc.Steps {
		if strings.Contains(st.Text, "frr-chi–frr-nyc (ospf): up -> down") && st.Count == 2 {
			folded = true
		}
	}
	if !folded {
		t.Fatalf("steps = %+v", inc.Steps)
	}
	// Quiet (incl. the convergence report 10s in) but still broken: ongoing.
	for range 15 {
		sim.tick(c)
	}
	if st := s.Incidents(1)[0].Status; st != "ongoing" {
		t.Fatalf("status while down = %s", st)
	}
	// Recovery joins the same incident, which then resolves.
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
	if !ok || linkByID(old, "frr-nyc>frr-chi:ospf").State != StateUp {
		t.Fatalf("replay at %s: %+v", before, linkByID(old, "frr-nyc>frr-chi:ospf"))
	}
	if now, _ := s.ReplayAt(c.t); linkByID(now, "frr-nyc>frr-chi:ospf").State != StateDown {
		t.Fatal("latest frame should show the link down")
	}
	if evs := s.EventsUntil(before, 100); len(evs) == 0 || evs[0].Time.After(before) {
		t.Fatalf("events until = %+v", evs)
	}
}

func TestSimTraceAndMovement(t *testing.T) {
	s, sim, c := newSimAgent(t)
	s.UseTracer(sim.Trace)
	sim.tick(c)
	res, err := s.Trace(context.Background(), "frr-sea", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Matches || len(res.Flows) != 2 || !res.Flows[0].Reached || len(res.Paths) != 1 ||
		strings.Join(res.Paths[0], ">") != "frr-nyc>frr-chi>frr-sea" || res.Flows[0].Hops[0].Node != "frr-chi" {
		t.Fatalf("trace = %+v", res)
	}

	// Seattle flies to Honolulu: far beyond the 3000 km radio range of its links.
	honolulu := model.Position{Lat: 21.31, Lng: -157.86} // Honolulu
	if err := sim.Move("frr-sea", []model.Position{honolulu}, 1e9, 3000); err != nil {
		t.Fatal(err)
	}
	sim.mu.Lock()
	sim.start = c.t.Add(-time.Hour) // far along the loop
	sim.route.Waypoints = []model.Position{honolulu}
	sim.mu.Unlock()
	sim.tick(c)
	sim.tick(c)
	topo := s.Topology()
	if p := nodeByID(topo, "frr-sea").Position; p == nil || p.Lat != honolulu.Lat {
		t.Fatalf("live position = %+v", p)
	}
	if l := linkByID(topo, "frr-den>frr-sea:ospf"); l.State != StateDown {
		t.Fatalf("out-of-range link = %+v", l)
	}
	if n := nodeByID(topo, "frr-den"); n.ProbeLatency == nil {
		t.Fatal("den should still be probed")
	}
	if got := s.Positions()["frr-sea"]; got.Lat != honolulu.Lat {
		t.Fatalf("positions = %+v", got)
	}
}

func TestRemoteStatusHysteresis(t *testing.T) {
	s, sim, c := newSimAgent(t)
	for range 3 {
		sim.tick(c)
	}
	// nyc -> sea runs over chi-sea (bgp, link 6); alternate its delay across the threshold.
	l := sim.links[6]
	for i := range 6 {
		l.extraLat, l.slowFrom = float64((i%2)*200), l.b
		sim.tick(c)
	}
	for _, e := range s.Events(200, "frr-sea") {
		if e.Type == "node-status" {
			t.Fatalf("flapping status reported: %s", e.Details)
		}
	}
	// A sustained change is reported.
	l.extraLat = 200
	sim.tick(c)
	sim.tick(c)
	if n := nodeByID(s.Topology(), "frr-sea"); n.Status != StatusDegraded {
		t.Fatalf("sea = %+v", n)
	}
}
