package agent

import (
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newSimAgent(t *testing.T) (*Store, *Simulator, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)}
	s := NewStore(DefaultConfig(), "frr-nyc")
	s.now = c.now
	sim, err := NewSimulator(s, 2*time.Second, "frr-nyc")
	if err != nil {
		t.Fatal(err)
	}
	return s, sim, c
}

func (sim *Simulator) tick(c *clock) {
	c.t = c.t.Add(2 * time.Second)
	sim.store.Ingest(sim.step(c.t))
}

func linkByID(topo Topology, id string) *LinkView {
	for i := range topo.Links {
		if topo.Links[i].ID == id {
			return &topo.Links[i]
		}
	}
	return nil
}

func nodeByID(topo Topology, id string) *NodeView {
	for i := range topo.Nodes {
		if topo.Nodes[i].ID == id {
			return &topo.Nodes[i]
		}
	}
	return nil
}

func TestLocalView(t *testing.T) {
	s, sim, c := newSimAgent(t)
	sim.tick(c)
	sim.tick(c)

	topo := s.Topology()
	if topo.Self != "frr-nyc" || len(topo.Nodes) != 5 || !topo.Nodes[0].Self {
		t.Fatalf("nodes = %+v", topo.Nodes)
	}

	for _, id := range []string{"frr-nyc>10.255.0.2:ospf", "10.255.0.2>frr-nyc:ospf", "frr-nyc>10.255.0.3:static", "10.255.0.3>frr-nyc:static"} {
		l := linkByID(topo, id)
		if l == nil || l.Seen != SeenLocal || l.State != StateUp || l.LatencyMs == nil || l.OneWayMs == nil || l.ThroughputBps <= 0 {
			t.Fatalf("local link %s = %+v", id, l)
		}
	}

	if out, in := linkByID(topo, "frr-nyc>10.255.0.2:ospf"), linkByID(topo, "10.255.0.2>frr-nyc:ospf"); out.ThroughputBps <= in.ThroughputBps {
		t.Fatalf("throughput out %v in %v", out.ThroughputBps, in.ThroughputBps)
	}

	for _, id := range []string{"10.255.0.2>10.255.0.4:ospf", "10.255.0.4>10.255.0.2:ospf", "10.255.0.4>10.255.0.5:ospf", "10.255.0.5>10.255.0.4:ospf"} {
		if l := linkByID(topo, id); l == nil || l.Seen != SeenLSDB || l.State != StateUp {
			t.Fatalf("lsdb link %s = %+v", id, l)
		}
	}

	if l := linkByID(topo, "10.255.0.2>10.255.0.3:bgp"); l != nil {
		t.Fatalf("unexpected remote bgp link %+v", l)
	}

	for _, n := range topo.Nodes {
		if n.Status != StatusHealthy {
			t.Fatalf("node %+v", n)
		}
	}
	if n := nodeByID(topo, "10.255.0.5"); n.Route == nil || len(n.Route.Vias) != 1 || n.Route.Vias[0] != "10.255.0.2" || n.ProbeLatency == nil {
		t.Fatalf("sea = %+v", n)
	}
	p, ok := s.ShortestPath("frr-nyc", "10.255.0.5", "cost")
	if !ok || len(p.Nodes) != 4 {
		t.Fatalf("path nyc->sea = %+v %v", p, ok)
	}
	r := s.Reachability()
	if len(r.Rows) != 4 {
		t.Fatalf("reach = %+v", r)
	}
	for _, row := range r.Rows {
		if !row.Reachable || row.Route == nil || row.Probed == nil || !*row.Probed {
			t.Fatalf("reach row %+v", row)
		}
	}
	if got := len(s.ProbeTargets()); got != 4 {
		t.Fatalf("probe targets = %d", got)
	}

	sim.links[0].down = true
	sim.tick(c)
	topo = s.Topology()
	if l := linkByID(topo, "frr-nyc>10.255.0.2:ospf"); l.State != StateDown || l.Flaps != 1 {
		t.Fatalf("after down: %+v", l)
	}
	if l := linkByID(topo, "10.255.0.4>10.255.0.5:ospf"); l.State != StateDown || l.Reason != "withdrawn from the OSPF database" {
		t.Fatalf("lsdb after down: %+v", l)
	}
	if l := linkByID(topo, "10.255.0.3>10.255.0.2:route"); l == nil || l.Seen != SeenRoute {
		t.Fatalf("inferred link: %+v", l)
	}
	p, _ = s.ShortestPath("frr-nyc", "10.255.0.2", "cost")
	if len(p.Nodes) != 3 || p.Nodes[1] != "10.255.0.3" {
		t.Fatalf("rerouted path = %+v", p)
	}
	found := false
	for _, e := range s.Events(100, "frr-nyc>10.255.0.2:ospf") {
		if e.Type == "link-state" && e.Severity == "error" {
			found = true
		}
	}
	if !found {
		t.Fatal("no link-down event")
	}

	sim.links[0].down = false
	sim.links[0].extraLat, sim.links[0].slowFrom = 100, 0
	sim.tick(c)
	topo = s.Topology()
	if l := linkByID(topo, "frr-nyc>10.255.0.2:ospf"); l.State != StateDegraded {
		t.Fatalf("delayed direction: %+v", l)
	}
	if l := linkByID(topo, "10.255.0.2>frr-nyc:ospf"); l.State != StateUp {
		t.Fatalf("reverse direction: %+v", l)
	}
	if l := linkByID(topo, "10.255.0.3>10.255.0.2:route"); l != nil {
		t.Fatalf("inferred link should be gone: %+v", l)
	}

	for range 8 {
		sim.tick(c)
	}
	if s.Topology().LastConvergenceMs == nil {
		t.Fatal("no convergence measurement")
	}

	sim.nodes[4].failed = c.t.Add(time.Minute)
	sim.tick(c)
	topo = s.Topology()
	if n := nodeByID(topo, "10.255.0.5"); n.Status != StatusDown {
		t.Fatalf("sea = %+v", n)
	}
	if l := linkByID(topo, "10.255.0.4>10.255.0.5:ospf"); l.State != StateDown {
		t.Fatalf("failed router link = %+v", l)
	}
	if len(s.LinkHistory("frr-nyc>10.255.0.2:ospf", time.Hour)) == 0 || len(s.NodeHistory("10.255.0.5", time.Hour)) == 0 {
		t.Fatal("no history")
	}
	if d, ok := s.NodeDetail("10.255.0.5"); !ok || d.Snapshot != nil || len(d.Links) == 0 {
		t.Fatalf("remote detail = %+v", d)
	}
	if d, ok := s.NodeDetail("frr-nyc"); !ok || d.Snapshot == nil {
		t.Fatal("self detail has no snapshot")
	}
}
