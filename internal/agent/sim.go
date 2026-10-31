package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"time"

	"frr-metrics/internal/geo"
	"frr-metrics/internal/graph"
	"frr-metrics/internal/model"
)

// Simulator models a 5-router FRR mesh with mixed OSPF, BGP and static links
// and produces the local snapshots one of those routers would collect, so a
// node agent and its dashboard can be developed without a Kubernetes cluster.
// Snapshots go through the same Ingest path a real collector uses.
type Simulator struct {
	store    *Store
	interval time.Duration
	self     int
	mu       sync.Mutex
	nodes    []*simNode
	links    []*simLink
	rng      *rand.Rand
	last     time.Time

	// Movement: when route is set, mobile travels it and link delays follow
	// the distance between nodes (fibre delay; loss beyond rangeKm).
	route   *geo.Route
	mobile  int
	rangeKm float64
	start   time.Time
}

type simNode struct {
	name    string
	pos     model.Position
	rid     string
	as      int64
	failed  time.Time // router is down until this time
	daemons []string
}

type simLink struct {
	a, b      int
	proto     string
	subnet    int
	baseLat   float64 // one-way, ms
	bps       float64 // offered load a->b; b->a is 60% of it
	down      bool
	extraLat  float64 // added one-way delay when sending from slowFrom (like netem)
	slowFrom  int
	loss      float64
	until     time.Time // auto-clear time for faults
	cost      int       // OSPF cost, part of the simulated running config
	rangeLoss float64   // loss from distance when nodes move
	bytesAB   uint64
	bytesBA   uint64
}

// SimNodes lists the simulated routers in a registry, keyed by name.
func SimNodes() Registry {
	r := Registry{}
	for _, n := range newMesh().nodes {
		r[n.name] = RegistryEntry{RouterID: n.rid, Lat: n.pos.Lat, Lng: n.pos.Lng}
	}
	return r
}

func newMesh() *Simulator {
	sim := &Simulator{rng: rand.New(rand.NewPCG(1, 2))}
	add := func(name string, lat, lng float64, daemons ...string) {
		i := len(sim.nodes) + 1
		sim.nodes = append(sim.nodes, &simNode{name: name, pos: model.Position{Lat: lat, Lng: lng},
			rid: fmt.Sprintf("10.255.0.%d", i), as: int64(65000 + i),
			daemons: append([]string{"mgmtd", "staticd", "zebra"}, daemons...)})
	}
	add("frr-nyc", 40.71, -74.01, "ospfd")
	add("frr-chi", 41.88, -87.63, "bgpd", "ospfd")
	add("frr-dal", 32.78, -96.80, "bgpd")
	add("frr-den", 39.74, -104.99, "bgpd", "ospfd")
	add("frr-sea", 47.61, -122.33, "bgpd", "ospfd")
	link := func(a, b int, proto string, lat, mbps float64) {
		sim.links = append(sim.links, &simLink{a: a, b: b, proto: proto, subnet: len(sim.links) + 1, baseLat: lat, bps: mbps * 1e6, cost: 10})
	}
	link(0, 1, "ospf", 4, 40)
	link(1, 3, "ospf", 6, 25)
	link(0, 2, "static", 10, 10)
	link(2, 3, "bgp", 5, 15)
	link(1, 2, "bgp", 6, 30)
	link(3, 4, "ospf", 8, 12)
	link(1, 4, "bgp", 12, 5)
	return sim
}

// NewSimulator simulates the mesh as seen from the router named self.
func NewSimulator(store *Store, interval time.Duration, self string) (*Simulator, error) {
	sim := newMesh()
	sim.store, sim.interval, sim.self = store, interval, -1
	for i, n := range sim.nodes {
		if n.name == self {
			sim.self = i
		}
	}
	if sim.self < 0 {
		return nil, fmt.Errorf("unknown simulated node %q", self)
	}
	return sim, nil
}

// Run produces a snapshot every interval. With chaos enabled it injects random faults.
func (sim *Simulator) Run(ctx context.Context, chaos bool) {
	t := time.NewTicker(sim.interval)
	defer t.Stop()
	nextChaos := time.Now().Add(15 * time.Second)
	for {
		now := time.Now()
		sim.mu.Lock()
		if chaos && now.After(nextChaos) {
			sim.injectRandom(now)
			nextChaos = now.Add(time.Duration(20+sim.rng.IntN(20)) * time.Second)
		}
		snap := sim.step(now)
		sim.mu.Unlock()
		sim.store.Ingest(snap)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// step advances traffic counters and expires faults, then snapshots self.
func (sim *Simulator) step(now time.Time) model.Snapshot {
	dt := sim.interval.Seconds()
	if !sim.last.IsZero() {
		dt = now.Sub(sim.last).Seconds()
	}
	sim.last = now
	for _, l := range sim.links {
		if !l.until.IsZero() && now.After(l.until) {
			l.down, l.extraLat, l.loss, l.until = false, 0, 0, time.Time{}
		}
		if sim.route != nil {
			sim.nodes[sim.mobile].pos = sim.route.At(now.Sub(sim.start).Hours())
			km := geo.DistanceKm(sim.nodes[l.a].pos, sim.nodes[l.b].pos)
			l.baseLat, l.rangeLoss = geo.FibreDelayMs(km), geo.LinkQuality(km, sim.rangeKm)
		}
		if !sim.linkDown(l, now) {
			jit := 0.7 + 0.6*sim.rng.Float64()
			l.bytesAB += uint64(l.bps * jit * (1 - l.loss/100) * dt / 8)
			l.bytesBA += uint64(0.6 * l.bps * jit * dt / 8)
		}
	}
	if sim.route != nil {
		pos := map[string]model.Position{}
		for _, n := range sim.nodes {
			pos[n.name] = n.pos
		}
		sim.store.SetPositions(pos)
	}
	return sim.snapshot(sim.self, now)
}

// Move makes the named node travel a loop of waypoints at speed (km/h);
// link delays then follow distance and links beyond rangeKm fail.
func (sim *Simulator) Move(node string, waypoints []model.Position, speedKmh, rangeKm float64) error {
	i := sim.index(node)
	if i < 0 {
		return fmt.Errorf("unknown simulated node %q", node)
	}
	sim.mu.Lock()
	defer sim.mu.Unlock()
	sim.route = &geo.Route{Waypoints: append([]model.Position{sim.nodes[i].pos}, waypoints...), SpeedKmh: speedKmh}
	sim.mobile, sim.rangeKm, sim.start = i, rangeKm, time.Now()
	return nil
}

func (sim *Simulator) linkDown(l *simLink, now time.Time) bool {
	return l.down || l.rangeLoss >= 100 || now.Before(sim.nodes[l.a].failed) || now.Before(sim.nodes[l.b].failed)
}

func (sim *Simulator) injectRandom(now time.Time) {
	l := sim.links[sim.rng.IntN(len(sim.links))]
	switch k := sim.rng.IntN(10); {
	case k < 3:
		l.down, l.until = true, now.Add(20*time.Second)
	case k < 6:
		l.extraLat, l.slowFrom, l.until = 40+sim.rng.Float64()*80, l.a, now.Add(30*time.Second)
	case k < 9:
		l.loss, l.slowFrom, l.until = 5+sim.rng.Float64()*20, l.a, now.Add(30*time.Second)
	default:
		// A remote router fails (never self: then there is nobody to watch).
		if i := sim.rng.IntN(len(sim.nodes)); i != sim.self {
			sim.nodes[i].failed = now.Add(20 * time.Second)
		}
	}
}

// routingGraph is the simulated routing decision over up links (cost 10 each).
func (sim *Simulator) routingGraph(now time.Time) *graph.Digraph {
	g := graph.New()
	for _, n := range sim.nodes {
		g.AddNode(n.name)
	}
	for i, l := range sim.links {
		if sim.linkDown(l, now) {
			continue
		}
		id := fmt.Sprint(i)
		g.AddEdge(graph.Edge{From: sim.nodes[l.a].name, To: sim.nodes[l.b].name, Weight: float64(l.cost), ID: id})
		g.AddEdge(graph.Edge{From: sim.nodes[l.b].name, To: sim.nodes[l.a].name, Weight: float64(l.cost), ID: id})
	}
	return g
}

// end returns node i's side of a link: local address, peer address, peer index.
func (l *simLink) end(i int) (local, peer string, peerIdx int, ok bool) {
	switch i {
	case l.a:
		return fmt.Sprintf("10.10.%d.1", l.subnet), fmt.Sprintf("10.10.%d.2", l.subnet), l.b, true
	case l.b:
		return fmt.Sprintf("10.10.%d.2", l.subnet), fmt.Sprintf("10.10.%d.1", l.subnet), l.a, true
	}
	return "", "", 0, false
}

// oneWay is the delay from node i across link l, in ms.
func (l *simLink) oneWay(i int) float64 {
	if i == l.slowFrom {
		return l.baseLat + l.extraLat
	}
	return l.baseLat
}

func (sim *Simulator) snapshot(i int, now time.Time) model.Snapshot {
	n := sim.nodes[i]
	pos := n.pos
	s := model.Snapshot{Node: n.name, Timestamp: now.UTC(), RouterID: n.rid, Position: &pos,
		IntervalSec: sim.interval.Seconds(), Daemons: n.daemons}
	s.Interfaces = append(s.Interfaces, model.Interface{Name: "lo", Up: true, MTU: 65536,
		Addresses: []string{"127.0.0.1/8", n.rid + "/32"}})
	s.Routes = append(s.Routes, model.Route{Prefix: n.rid + "/32", Protocol: "connected", Selected: true, Interface: "lo", Connected: true})

	g := sim.routingGraph(now)
	eth := 0
	for _, l := range sim.links {
		local, peer, pi, ok := l.end(i)
		if !ok {
			continue
		}
		down := sim.linkDown(l, now)
		eth++
		ifname := fmt.Sprintf("eth%d", eth)
		tx, rx := l.bytesAB, l.bytesBA
		if i == l.b {
			tx, rx = rx, tx
		}
		s.Interfaces = append(s.Interfaces, model.Interface{Name: ifname, Up: !l.down, MTU: 1500,
			Addresses: []string{local + "/24"}, OSPFCost: map[bool]int{true: l.cost}[l.proto == "ospf"],
			TxBytes: tx, RxBytes: rx, TxPackets: tx / 1200, RxPackets: rx / 1200})
		if !l.down {
			s.Routes = append(s.Routes, model.Route{Prefix: fmt.Sprintf("10.10.%d.0/24", l.subnet), Protocol: "connected",
				Selected: true, Interface: ifname, Connected: true})
		}
		peerNode := sim.nodes[pi]
		switch l.proto {
		case "ospf":
			if !down {
				s.OSPFNeighbors = append(s.OSPFNeighbors, model.OSPFNeighbor{RouterID: peerNode.rid, State: "Full/DR",
					Address: peer, Interface: ifname, UptimeSec: 3600})
			}
		case "bgp":
			st := "Established"
			if down {
				st = "Active"
			}
			s.BGPPeers = append(s.BGPPeers, model.BGPPeer{Address: peer, RouterID: peerNode.rid, Hostname: peerNode.name,
				RemoteAS: peerNode.as, State: st, PrefixesReceived: map[bool]int{true: len(sim.nodes) - 1}[!down], UptimeSec: 3600})
		case "static":
			s.Routes = append(s.Routes, model.Route{Prefix: peerNode.rid + "/32", Protocol: "static", Selected: !down,
				Distance: 1, NextHop: peer, Interface: ifname, NextHops: []model.NextHop{{IP: peer, Interface: ifname, Active: !down}}})
		}
		s.Probes = append(s.Probes, sim.probe(peer, "link", []*simLink{l}, []int{i}, !down))
	}

	// Routes and end-to-end probes to every other router's loopback.
	for j, o := range sim.nodes {
		if j == i {
			continue
		}
		path, ok := g.ShortestPath(n.name, o.name)
		if !ok || len(path.Edges) == 0 {
			s.Probes = append(s.Probes, model.Probe{Address: o.rid, Kind: "e2e", Sent: 5, LossPct: 100})
			continue
		}
		var hops []*simLink
		var from []int
		for k, e := range path.Edges {
			hops = append(hops, sim.linkByID(e))
			from = append(from, sim.index(path.Nodes[k]))
		}
		_, nh, _, _ := hops[0].end(i)
		// The route is learned through the first dynamic protocol along the path.
		proto := "static"
		for _, h := range hops {
			if h.proto != "static" {
				proto = h.proto
				break
			}
		}
		if !(hops[0].proto == "static" && len(hops) == 1) {
			s.Routes = append(s.Routes, model.Route{Prefix: o.rid + "/32", Protocol: proto, Selected: true,
				Metric: int(path.Cost), NextHop: nh})
		}
		s.Probes = append(s.Probes, sim.probe(o.rid, "e2e", hops, from, now.After(o.failed)))
	}

	if set(n.daemons)["ospfd"] {
		s.OSPFRouters, s.OSPFNetworks = sim.lsdb(i, now)
		s.OSPFLSACount = len(s.OSPFRouters) + len(s.OSPFNetworks)
	}
	s.Config = sim.config(i)
	return s
}

// probe simulates 5 echo packets along hops (traversed from node from[k] on hop k).
func (sim *Simulator) probe(addr, kind string, hops []*simLink, from []int, alive bool) model.Probe {
	p := model.Probe{Address: addr, Kind: kind, Sent: 5, LossPct: 100}
	if !alive {
		return p
	}
	// Loss and extra delay apply in the impaired direction only (like netem).
	var fwd, rev float64
	fwdDeliver, revDeliver := 1.0, 1.0
	for k, l := range hops {
		fwd += l.oneWay(from[k])
		other := l.a
		if from[k] == l.a {
			other = l.b
		}
		rev += l.oneWay(other)
		if from[k] == l.slowFrom {
			fwdDeliver *= 1 - l.loss/100
		} else {
			revDeliver *= 1 - l.loss/100
		}
		fwdDeliver *= 1 - l.rangeLoss/100
		revDeliver *= 1 - l.rangeLoss/100
	}
	arrived := 0
	for range 5 {
		if sim.rng.Float64() < fwdDeliver {
			arrived++
			if sim.rng.Float64() < revDeliver {
				p.Received++
			}
		}
	}
	p.LossPct = 100 * float64(5-p.Received) / 5
	fl := 100 * float64(5-arrived) / 5
	p.ForwardLossPct = &fl
	if arrived > 0 {
		rl := 100 * float64(arrived-p.Received) / float64(arrived)
		p.ReverseLossPct = &rl
	}
	if p.Received > 0 {
		f := round2(fwd + sim.rng.Float64()*0.5)
		p.ForwardMs, p.Clock = &f, "synced"
		p.LatencyMs = round2(f + rev + sim.rng.Float64()*0.5)
		p.JitterMs = round2(0.2 + sim.rng.Float64())
	}
	return p
}

// lsdb builds the OSPF database node i holds: router- and network-LSAs for
// every router in its OSPF area (the routers reachable over up OSPF links).
func (sim *Simulator) lsdb(i int, now time.Time) ([]model.OSPFRouterLSA, []model.OSPFNetworkLSA) {
	area := map[int]bool{i: true}
	for grown := true; grown; {
		grown = false
		for _, l := range sim.links {
			if l.proto != "ospf" || sim.linkDown(l, now) {
				continue
			}
			if area[l.a] != area[l.b] {
				area[l.a], area[l.b], grown = true, true, true
			}
		}
	}
	var routers []model.OSPFRouterLSA
	var nets []model.OSPFNetworkLSA
	for k, n := range sim.nodes {
		if !area[k] {
			continue
		}
		lsa := model.OSPFRouterLSA{RouterID: n.rid}
		for _, l := range sim.links {
			local, _, _, ok := l.end(k)
			if !ok || l.proto != "ospf" || sim.linkDown(l, now) {
				continue
			}
			dr := fmt.Sprintf("10.10.%d.2", l.subnet) // the b side is DR
			lsa.Links = append(lsa.Links, model.OSPFRouterLink{Type: "transit", ID: dr, Data: local, Metric: 10})
			if k == l.b {
				nets = append(nets, model.OSPFNetworkLSA{DR: dr, Mask: 24,
					Routers: []string{sim.nodes[l.a].rid, sim.nodes[l.b].rid}})
			}
		}
		lsa.Links = append(lsa.Links, model.OSPFRouterLink{Type: "stub", ID: n.rid, Data: "255.255.255.255"})
		routers = append(routers, lsa)
	}
	return routers, nets
}

func (sim *Simulator) linkByID(id string) *simLink {
	var i int
	fmt.Sscan(id, &i)
	return sim.links[i]
}

func (sim *Simulator) index(name string) int {
	for i, n := range sim.nodes {
		if n.name == name {
			return i
		}
	}
	return -1
}

// FaultRequest is the body of POST /api/v1/sim/fault.
type FaultRequest struct {
	A     string  `json:"a"`
	B     string  `json:"b"`
	Kind  string  `json:"kind"` // down | latency | loss | clear | node-fail
	Value float64 `json:"value"`
	For   string  `json:"for"` // duration, empty = until cleared
}

// HandleFault lets the dashboard or curl inject faults into the simulation.
// Latency is added in the a -> b direction only.
func (sim *Simulator) HandleFault(w http.ResponseWriter, r *http.Request) {
	var f FaultRequest
	if err := json.NewDecoder(r.Body).Decode(&f); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var until time.Time
	if d, err := time.ParseDuration(f.For); err == nil {
		until = time.Now().Add(d)
	}
	sim.mu.Lock()
	defer sim.mu.Unlock()
	if f.Kind == "node-fail" {
		i := sim.index(f.A)
		if i < 0 || i == sim.self {
			http.Error(w, "unknown or local node", http.StatusBadRequest)
			return
		}
		if until.IsZero() {
			until = time.Now().Add(30 * time.Second)
		}
		sim.nodes[i].failed = until
		writeJSON(w, map[string]string{"ok": "failed " + f.A})
		return
	}
	for _, l := range sim.links {
		an, bn := sim.nodes[l.a].name, sim.nodes[l.b].name
		if !(an == f.A && bn == f.B || an == f.B && bn == f.A) {
			continue
		}
		switch f.Kind {
		case "down":
			l.down = true
		case "latency":
			l.extraLat, l.slowFrom = f.Value, sim.index(f.A)
		case "loss":
			l.loss, l.slowFrom = f.Value, sim.index(f.A)
		case "cost":
			l.cost = max(int(f.Value), 1) // an OSPF cost change shows up in the running config
		case "clear":
			l.down, l.extraLat, l.loss = false, 0, 0
		default:
			http.Error(w, "unknown kind", http.StatusBadRequest)
			return
		}
		l.until = until
		writeJSON(w, map[string]string{"ok": f.Kind + " " + f.A + "-" + f.B})
		return
	}
	http.Error(w, "no such link", http.StatusNotFound)
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// config renders a plausible FRR running config for node i, so config
// history and diffs work in simulation (a "cost" fault edits it).
func (sim *Simulator) config(i int) string {
	n := sim.nodes[i]
	var b strings.Builder
	fmt.Fprintf(&b, "frr version 10.2.1\nfrr defaults traditional\nhostname %s\nservice integrated-vtysh-config\n!\n", n.name)
	eth := 0
	var bgp []string
	for _, l := range sim.links {
		_, peer, pi, ok := l.end(i)
		if !ok {
			continue
		}
		eth++
		fmt.Fprintf(&b, "interface eth%d\n", eth)
		if l.proto == "ospf" {
			fmt.Fprintf(&b, " ip ospf area 0\n ip ospf cost %d\n", l.cost)
		}
		b.WriteString("exit\n!\n")
		switch l.proto {
		case "bgp":
			bgp = append(bgp, fmt.Sprintf(" neighbor %s remote-as %d", peer, sim.nodes[pi].as))
		case "static":
			fmt.Fprintf(&b, "ip route %s/32 %s\n!\n", sim.nodes[pi].rid, peer)
		}
	}
	if set(n.daemons)["ospfd"] {
		fmt.Fprintf(&b, "router ospf\n ospf router-id %s\nexit\n!\n", n.rid)
	}
	if len(bgp) > 0 {
		fmt.Fprintf(&b, "router bgp %d\n bgp router-id %s\n%s\nexit\n!\n", n.as, n.rid, strings.Join(bgp, "\n"))
	}
	return strings.TrimSpace(b.String())
}

// Trace simulates a traceroute along the simulated routing (one path: the
// simulator does not model ECMP), answering with each router's address on
// the link the probe arrived over.
func (sim *Simulator) Trace(_ context.Context, dst string, flows int) ([]model.TraceFlow, error) {
	sim.mu.Lock()
	defer sim.mu.Unlock()
	now := time.Now()
	j := -1
	for k, n := range sim.nodes {
		if n.rid == dst {
			j = k
		}
	}
	if j < 0 {
		return nil, fmt.Errorf("no simulated router %s", dst)
	}
	p, ok := sim.routingGraph(now).ShortestPath(sim.nodes[sim.self].name, sim.nodes[j].name)
	var out []model.TraceFlow
	for f := 0; f < flows; f++ {
		flow := model.TraceFlow{SrcPort: 40000 + f}
		var rtt float64
		from := sim.self
		for k, e := range p.Edges {
			if !ok {
				break
			}
			l := sim.linkByID(e)
			next := sim.index(p.Nodes[k+1])
			rtt += l.oneWay(from) + l.oneWay(next)
			_, addr, _, _ := l.end(from) // the next router's address on this link
			if next == j {
				addr = dst
			}
			flow.Hops = append(flow.Hops, model.TraceHop{TTL: k + 1, Address: addr, RTTMs: round2(rtt + sim.rng.Float64()*0.3)})
			from = next
		}
		flow.Reached = ok && now.After(sim.nodes[j].failed)
		out = append(out, flow)
	}
	return out, nil
}
