package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	// nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used - deterministic simulator
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"frr-control-plane/internal/graph"
	"frr-control-plane/internal/model"
)

type Simulator struct {
	store    *Store
	interval time.Duration
	self     int
	mu       sync.Mutex
	nodes    []*simNode
	links    []*simLink
	rng      *rand.Rand
	last     time.Time
}

type simNode struct {
	name    string
	rid     string
	as      int64
	failed  time.Time
	daemons []string
}

type simLink struct {
	a, b     int
	proto    string
	subnet   int
	baseLat  float64
	bps      float64
	down     bool
	extraLat float64
	slowFrom int
	loss     float64
	until    time.Time
	cost     int
	bytesAB  uint64
	bytesBA  uint64
}

func newMesh() *Simulator {
	sim := &Simulator{rng: rand.New(rand.NewPCG(1, 2))} // #nosec G404 -- deterministic simulator, not security
	add := func(name string, daemons ...string) {
		i := len(sim.nodes) + 1
		sim.nodes = append(sim.nodes, &simNode{name: name,
			rid: fmt.Sprintf("10.255.0.%d", i), as: int64(65000 + i),
			daemons: append([]string{"mgmtd", "staticd", "zebra"}, daemons...)})
	}
	add("frr-nyc", "ospfd")
	add("frr-chi", "bgpd", "ospfd")
	add("frr-dal", "bgpd")
	add("frr-den", "bgpd", "ospfd")
	add("frr-sea", "bgpd", "ospfd")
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
		if !sim.linkDown(l, now) {
			jit := 0.7 + 0.6*sim.rng.Float64()
			l.bytesAB += uint64(l.bps * jit * (1 - l.loss/100) * dt / 8)
			l.bytesBA += uint64(0.6 * l.bps * jit * dt / 8)
		}
	}
	return sim.snapshot(sim.self, now)
}

func (sim *Simulator) linkDown(l *simLink, now time.Time) bool {
	return l.down || now.Before(sim.nodes[l.a].failed) || now.Before(sim.nodes[l.b].failed)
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

		if i := sim.rng.IntN(len(sim.nodes)); i != sim.self {
			sim.nodes[i].failed = now.Add(20 * time.Second)
		}
	}
}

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

func (l *simLink) end(i int) (local, peer string, peerIdx int, ok bool) {
	switch i {
	case l.a:
		return fmt.Sprintf("10.10.%d.1", l.subnet), fmt.Sprintf("10.10.%d.2", l.subnet), l.b, true
	case l.b:
		return fmt.Sprintf("10.10.%d.2", l.subnet), fmt.Sprintf("10.10.%d.1", l.subnet), l.a, true
	}
	return "", "", 0, false
}

func (l *simLink) oneWay(i int) float64 {
	if i == l.slowFrom {
		return l.baseLat + l.extraLat
	}
	return l.baseLat
}

func (sim *Simulator) linkByID(id string) *simLink {
	var i int
	_, _ = fmt.Sscan(id, &i)
	return sim.links[i]
}

func (sim *Simulator) index(name string) int {
	for i, n := range sim.nodes {
		if n.name == name || n.rid == name {
			return i
		}
	}
	return -1
}

type FaultRequest struct {
	A     string  `json:"a"`
	B     string  `json:"b"`
	Kind  string  `json:"kind"`
	Value float64 `json:"value"`
	For   string  `json:"for"`
}

func (sim *Simulator) HandleFault(w http.ResponseWriter, r *http.Request) {
	var f FaultRequest
	if err := json.NewDecoder(r.Body).Decode(&f); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	sim.mu.Lock()
	defer sim.mu.Unlock()
	if err := sim.applyFault(f); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"ok": f.Kind + " " + f.A + "-" + f.B})
}

func (sim *Simulator) applyFault(f FaultRequest) error {
	var until time.Time
	if d, err := time.ParseDuration(f.For); err == nil {
		until = time.Now().Add(d)
	}
	if f.Kind == "node-fail" {
		i := sim.index(f.A)
		if i < 0 || i == sim.self {
			return errors.New("unknown or local node")
		}
		if until.IsZero() {
			until = time.Now().Add(30 * time.Second)
		}
		sim.nodes[i].failed = until
		return nil
	}

	l := sim.linkBetween(sim.index(f.A), sim.index(f.B))
	if l == nil {
		return errors.New("no such link")
	}
	switch f.Kind {
	case "down":
		l.down = true
	case "latency":
		l.extraLat, l.slowFrom = f.Value, sim.index(f.A)
	case "loss":
		l.loss, l.slowFrom = f.Value, sim.index(f.A)
	case "cost":
		l.cost = max(int(f.Value), 1)
	case "clear":
		l.down, l.extraLat, l.loss = false, 0, 0
	default:
		return errors.New("unknown kind")
	}
	l.until = until
	return nil
}

func (sim *Simulator) linkBetween(a, b int) *simLink {
	for _, l := range sim.links {
		if l.a == a && l.b == b || l.a == b && l.b == a {
			return l
		}
	}
	return nil
}

func IsSimNode(name string) bool { return newMesh().index(name) >= 0 }
