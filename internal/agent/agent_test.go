package agent

import (
	"testing"
	"time"
)

// clock lets tests advance time deterministically.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// newSimAgent is the agent on frr-nyc of the simulated mesh:
// nyc -ospf- chi -ospf- den -ospf- sea, nyc -static- dal, dal -bgp- den,
// chi -bgp- dal, chi -bgp- sea. nyc runs only ospfd.
func newSimAgent(t *testing.T) (*Store, *Simulator, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)}
	s := NewStore(DefaultConfig(), "frr-nyc", SimNodes())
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

	// Both directions of nyc's own adjacencies are measured locally.
	for _, id := range []string{"frr-nyc>frr-chi:ospf", "frr-chi>frr-nyc:ospf", "frr-nyc>frr-dal:static", "frr-dal>frr-nyc:static"} {
		l := linkByID(topo, id)
		if l == nil || l.Seen != SeenLocal || l.State != StateUp || l.LatencyMs == nil || l.OneWayMs == nil || l.ThroughputBps <= 0 {
			t.Fatalf("local link %s = %+v", id, l)
		}
	}
	// Outbound uses transmit counters, inbound receive counters (40 vs 24 Mbps offered).
	if out, in := linkByID(topo, "frr-nyc>frr-chi:ospf"), linkByID(topo, "frr-chi>frr-nyc:ospf"); out.ThroughputBps <= in.ThroughputBps {
		t.Fatalf("throughput out %v in %v", out.ThroughputBps, in.ThroughputBps)
	}
	// The rest of the OSPF area comes from the link-state database.
	for _, id := range []string{"frr-chi>frr-den:ospf", "frr-den>frr-chi:ospf", "frr-den>frr-sea:ospf", "frr-sea>frr-den:ospf"} {
		if l := linkByID(topo, id); l == nil || l.Seen != SeenLSDB || l.State != StateUp {
			t.Fatalf("lsdb link %s = %+v", id, l)
		}
	}
	// BGP sessions between other routers are invisible from nyc.
	if l := linkByID(topo, "frr-chi>frr-dal:bgp"); l != nil {
		t.Fatalf("unexpected remote bgp link %+v", l)
	}

	for _, n := range topo.Nodes {
		if n.Status != StatusHealthy || n.Position == nil {
			t.Fatalf("node %+v", n)
		}
	}
	if n := nodeByID(topo, "frr-sea"); n.Route == nil || len(n.Route.Vias) != 1 || n.Route.Vias[0] != "frr-chi" || n.ProbeLatency == nil {
		t.Fatalf("sea = %+v", n)
	}
	p, ok := s.ShortestPath("frr-nyc", "frr-sea", "cost")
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

	// nyc-chi goes down: local links down, the LSDB empties, and chi is
	// reached via dal, a hop nyc can only infer from its routing table.
	sim.links[0].down = true
	sim.tick(c)
	topo = s.Topology()
	if l := linkByID(topo, "frr-nyc>frr-chi:ospf"); l.State != StateDown || l.Flaps != 1 {
		t.Fatalf("after down: %+v", l)
	}
	if l := linkByID(topo, "frr-den>frr-sea:ospf"); l.State != StateDown || l.Reason != "withdrawn from the OSPF database" {
		t.Fatalf("lsdb after down: %+v", l)
	}
	if l := linkByID(topo, "frr-dal>frr-chi:route"); l == nil || l.Seen != SeenRoute {
		t.Fatalf("inferred link: %+v", l)
	}
	p, _ = s.ShortestPath("frr-nyc", "frr-chi", "cost")
	if len(p.Nodes) != 3 || p.Nodes[1] != "frr-dal" {
		t.Fatalf("rerouted path = %+v", p)
	}
	found := false
	for _, e := range s.Events(100, "frr-nyc>frr-chi:ospf") {
		if e.Type == "link-state" && e.Severity == "error" {
			found = true
		}
	}
	if !found {
		t.Fatal("no link-down event")
	}

	// Recovery; then delay only nyc -> chi: just that direction degrades.
	sim.links[0].down = false
	sim.links[0].extraLat, sim.links[0].slowFrom = 100, 0
	sim.tick(c)
	topo = s.Topology()
	if l := linkByID(topo, "frr-nyc>frr-chi:ospf"); l.State != StateDegraded {
		t.Fatalf("delayed direction: %+v", l)
	}
	if l := linkByID(topo, "frr-chi>frr-nyc:ospf"); l.State != StateUp {
		t.Fatalf("reverse direction: %+v", l)
	}
	if l := linkByID(topo, "frr-dal>frr-chi:route"); l != nil {
		t.Fatalf("inferred link should be gone: %+v", l)
	}

	// Convergence is reported once routes settle.
	for range 8 {
		sim.tick(c)
	}
	if s.Topology().LastConvergenceMs == nil {
		t.Fatal("no convergence measurement")
	}

	// A remote router fails: its probe goes dark and its LSDB links are withdrawn.
	sim.nodes[4].failed = c.t.Add(time.Minute)
	sim.tick(c)
	topo = s.Topology()
	if n := nodeByID(topo, "frr-sea"); n.Status != StatusDown {
		t.Fatalf("sea = %+v", n)
	}
	if l := linkByID(topo, "frr-den>frr-sea:ospf"); l.State != StateDown {
		t.Fatalf("failed router link = %+v", l)
	}
	if len(s.LinkHistory("frr-nyc>frr-chi:ospf", time.Hour)) == 0 || len(s.NodeHistory("frr-sea", time.Hour)) == 0 {
		t.Fatal("no history")
	}
	if d, ok := s.NodeDetail("frr-sea"); !ok || d.Snapshot != nil || len(d.Links) == 0 {
		t.Fatalf("remote detail = %+v", d)
	}
	if d, ok := s.NodeDetail("frr-nyc"); !ok || d.Snapshot == nil {
		t.Fatal("self detail has no snapshot")
	}
}
