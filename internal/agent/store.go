package agent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"frr-metrics/internal/graph"
	"frr-metrics/internal/model"
)

type linkState struct {
	view     LinkView
	lastSeen time.Time // last time a snapshot produced this link
}

// convergence tracks the time from a topology change until routing tables
// settle. A window opens at the earliest sign of change (a kernel link event,
// a link-state transition or a route change) and closes after 10s without
// route changes; convergence = last route change - window start.
type convergence struct {
	pending         bool
	trigger         time.Time
	lastRouteChange time.Time
	routeChanges    int
	lastMs          *float64
}

func (c *convergence) open(t time.Time) {
	if !c.pending {
		c.pending, c.trigger, c.routeChanges = true, t, 0
	} else if t.Before(c.trigger) {
		c.trigger = t
	}
}

func (c *convergence) route(t time.Time) {
	c.open(t)
	c.routeChanges++
	if t.After(c.lastRouteChange) {
		c.lastRouteChange = t
	}
}

// Store holds this node's state. All methods are safe for concurrent use.
type Store struct {
	mu       sync.Mutex
	cfg      Config
	self     string // this node's name
	registry Registry

	snap     *model.Snapshot
	received time.Time
	txBps    map[string]float64 // interface -> transmit rate
	rxBps    map[string]float64 // interface -> receive rate

	links     map[string]*linkState
	events    []Event
	nextID    int64
	pending   []Event // events not yet broadcast
	nodeHist  map[string]*ring[NodeSample]
	linkHist  map[string]*ring[LinkSample]
	topo      Topology
	byCost    *graph.Digraph
	byLatency *graph.Digraph
	targets   []model.ProbeTarget
	conv      convergence

	hist        *HistoryDB
	alerter     *Alerter
	kernelTimed bool              // route changes come from netlink, not snapshot diffs
	nodeStatus  map[string]string // last status of remote nodes, for node-status events
	histErr     time.Time
	livePos     map[string]model.Position // live positions (GPS feed), override the registry

	configs         []ConfigVersion
	incidents       []*Incident
	nextIncident    int64
	dirtyIncidents  map[int64]bool
	frames          *ring[Topology] // in-memory replay when there is no database
	tracer          Tracer
	addrNames       map[string]string // interface or loopback address -> node name (last view)
	statusCandidate map[string]string // remote node status waiting for confirmation
	subs            map[chan []byte]struct{}
	now             func() time.Time
}

func NewStore(cfg Config, self string, registry Registry) *Store {
	if registry == nil {
		registry = Registry{}
	}
	return &Store{
		cfg: cfg, self: self, registry: registry,
		links:    map[string]*linkState{},
		nodeHist: map[string]*ring[NodeSample]{}, linkHist: map[string]*ring[LinkSample]{},
		byCost: graph.New(), byLatency: graph.New(),
		subs: map[chan []byte]struct{}{}, now: time.Now, nodeStatus: map[string]string{}, livePos: map[string]model.Position{},
		dirtyIncidents: map[int64]bool{}, frames: newRing[Topology](cfg.HistorySize),
		statusCandidate: map[string]string{},
	}
}

// UseHistory persists history in h and seeds the event log from it.
func (s *Store) UseHistory(h *HistoryDB) error {
	evs, err := h.RecentEvents(s.cfg.MaxEvents)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfgs, err := h.loadConfigs()
	if err != nil {
		return err
	}
	incs, err := h.loadIncidents()
	if err != nil {
		return err
	}
	s.hist, s.events, s.configs, s.incidents = h, evs, cfgs, incs
	if n := len(incs); n > 0 {
		s.nextIncident = incs[n-1].ID
	}
	if len(evs) > 0 {
		s.nextID = evs[len(evs)-1].ID
	}
	return nil
}

// UseAlerter sends matching events to a webhook.
func (s *Store) UseAlerter(a *Alerter) {
	s.mu.Lock()
	s.alerter = a
	s.mu.Unlock()
}

// Kernel records a netlink event. Once any arrives, route changes are timed
// from the kernel instead of from snapshot diffs.
func (s *Store) Kernel(kind, iface, prefix string, t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch kind {
	case "route-add", "route-del":
		s.kernelTimed = true
		s.routeChanged(t)
	case "link-up", "link-down":
		s.kernelTimed = true
		// A carrier change is a precise new start: report any window still
		// open (e.g. from startup) instead of merging this change into it.
		if s.conv.pending {
			s.finishConvergence()
		}
		s.conv.open(t)
		s.event(s.self, "node", "interface-change", sev(kind == "link-up"), fmt.Sprintf("kernel: %s carrier %s", iface, kind[5:]))
	}
}

// Ingest records a new local snapshot, recomputes the view and broadcasts it.
func (s *Store) Ingest(snap model.Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	// Config first: a config change usually causes the route changes seen in
	// the same poll, so it should open the incident they belong to.
	if s.snap != nil {
		s.trackConfig(snap.Config, now)
	}
	if s.snap == nil {
		s.event(s.self, "node", "agent-start", "info", "first snapshot collected")
	} else {
		s.diffSnapshots(s.snap, &snap)
	}
	s.txBps, s.rxBps = map[string]float64{}, map[string]float64{}
	if s.snap != nil {
		dt := snap.Timestamp.Sub(s.snap.Timestamp).Seconds()
		prev := map[string]model.Interface{}
		for _, i := range s.snap.Interfaces {
			prev[i.Name] = i
		}
		for _, i := range snap.Interfaces {
			p, ok := prev[i.Name]
			if !ok || dt <= 0 {
				continue
			}
			if i.TxBytes >= p.TxBytes {
				s.txBps[i.Name] = float64(i.TxBytes-p.TxBytes) * 8 / dt
			}
			if i.RxBytes >= p.RxBytes {
				s.rxBps[i.Name] = float64(i.RxBytes-p.RxBytes) * 8 / dt
			}
		}
	}
	if s.snap == nil {
		s.trackConfig(snap.Config, now) // baseline
	}
	s.snap = &snap
	s.received = now
	s.recomputeLocked(now)
}

// ProbeTargets returns the router IDs of every other known router.
func (s *Store) ProbeTargets() []model.ProbeTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.ProbeTarget(nil), s.targets...)
}

// diffSnapshots emits events for changes between two local snapshots.
func (s *Store) diffSnapshots(old, cur *model.Snapshot) {
	n := s.self
	od, cd := set(old.Daemons), set(cur.Daemons)
	for d := range cd {
		if !od[d] {
			s.event(n, "node", "daemon-change", "info", d+" started")
		}
	}
	for d := range od {
		if !cd[d] {
			s.event(n, "node", "daemon-change", "error", d+" stopped")
		}
	}
	oi := map[string]bool{}
	for _, i := range old.Interfaces {
		oi[i.Name] = i.Up
	}
	for _, i := range cur.Interfaces {
		if up, ok := oi[i.Name]; !ok {
			s.event(n, "node", "interface-change", "info", fmt.Sprintf("interface %s appeared (%s)", i.Name, updown(i.Up)))
		} else if up != i.Up {
			s.event(n, "node", "interface-change", sev(i.Up), fmt.Sprintf("interface %s went %s", i.Name, updown(i.Up)))
		}
		delete(oi, i.Name)
	}
	for name := range oi {
		s.event(n, "node", "interface-change", "warning", "interface "+name+" removed")
	}
	on := map[string]string{}
	for _, x := range old.OSPFNeighbors {
		on[x.RouterID] = x.State
	}
	for _, x := range cur.OSPFNeighbors {
		if st, ok := on[x.RouterID]; !ok {
			s.event(n, "node", "neighbor-change", sev(x.Full()), fmt.Sprintf("OSPF neighbor %s appeared (%s)", x.RouterID, x.State))
		} else if st != x.State {
			s.event(n, "node", "neighbor-change", sev(x.Full()), fmt.Sprintf("OSPF neighbor %s: %s -> %s", x.RouterID, st, x.State))
		}
		delete(on, x.RouterID)
	}
	for rid, st := range on {
		s.event(n, "node", "neighbor-change", "error", fmt.Sprintf("OSPF neighbor %s lost (was %s)", rid, st))
	}
	ob := map[string]string{}
	for _, x := range old.BGPPeers {
		ob[x.Address] = x.State
	}
	for _, x := range cur.BGPPeers {
		if st, ok := ob[x.Address]; !ok {
			s.event(n, "node", "neighbor-change", sev(x.Established()), fmt.Sprintf("BGP peer %s appeared (%s)", x.Address, x.State))
		} else if st != x.State {
			s.event(n, "node", "neighbor-change", sev(x.Established()), fmt.Sprintf("BGP peer %s: %s -> %s", x.Address, st, x.State))
		}
		delete(ob, x.Address)
	}
	for addr := range ob {
		s.event(n, "node", "neighbor-change", "error", "BGP peer "+addr+" removed")
	}
	o6 := map[string]string{}
	for _, x := range old.OSPF6Neighbors {
		o6[x.RouterID] = x.State
	}
	for _, x := range cur.OSPF6Neighbors {
		if st, ok := o6[x.RouterID]; !ok {
			s.event(n, "node", "neighbor-change", sev(x.Full()), fmt.Sprintf("OSPFv3 neighbor %s appeared (%s)", x.RouterID, x.State))
		} else if st != x.State {
			s.event(n, "node", "neighbor-change", sev(x.Full()), fmt.Sprintf("OSPFv3 neighbor %s: %s -> %s", x.RouterID, st, x.State))
		}
		delete(o6, x.RouterID)
	}
	for rid, st := range o6 {
		s.event(n, "node", "neighbor-change", "error", fmt.Sprintf("OSPFv3 neighbor %s lost (was %s)", rid, st))
	}
	ob6 := map[string]string{}
	for _, x := range old.BFDPeers {
		ob6[x.Peer+"%"+x.Interface] = x.Status
	}
	for _, x := range cur.BFDPeers {
		k := x.Peer + "%" + x.Interface
		if st, ok := ob6[k]; ok && st != x.Status {
			sv := "info"
			if x.Status == "down" {
				sv = "error"
			}
			s.event(n, "node", "bfd-change", sv, fmt.Sprintf("BFD %s (%s): %s -> %s", x.Peer, x.Interface, st, x.Status))
		}
	}
	if len(old.OSPFRouters) != len(cur.OSPFRouters) {
		s.event(n, "node", "lsdb-change", "info", fmt.Sprintf("OSPF database now has %d routers (was %d)", len(cur.OSPFRouters), len(old.OSPFRouters)))
	}
	// The key covers the whole set of active next hops, so FRR reordering an
	// ECMP set is not reported as a change.
	key := func(r model.Route) string {
		var hs []string
		for _, nh := range hops(r) {
			hs = append(hs, nh.IP+" "+nh.Interface)
		}
		if len(hs) == 0 {
			return r.Protocol + " via - " + r.Interface
		}
		sort.Strings(hs)
		return r.Protocol + " via " + strings.Join(hs, " + ")
	}
	or := map[string]string{}
	for _, r := range old.Routes {
		if r.Selected {
			or[r.Prefix] = key(r)
		}
	}
	changed := false
	for _, r := range cur.Routes {
		if !r.Selected {
			continue
		}
		if k, ok := or[r.Prefix]; !ok {
			s.event(n, "node", "route-added", "info", fmt.Sprintf("%s (%s)", r.Prefix, key(r)))
			changed = true
		} else if k != key(r) {
			s.event(n, "node", "route-changed", "warning", fmt.Sprintf("%s: %s -> %s", r.Prefix, k, key(r)))
			changed = true
		}
		delete(or, r.Prefix)
	}
	for p, k := range or {
		s.event(n, "node", "route-removed", "warning", fmt.Sprintf("%s (was %s)", p, k))
		changed = true
	}
	if changed && !s.kernelTimed {
		s.routeChanged(s.now())
	}
}

func (s *Store) event(subject, kind, typ, severity, details string) {
	s.nextID++
	e := Event{ID: s.nextID, Time: s.now().UTC(), Subject: subject, Kind: kind, Type: typ, Severity: severity, Details: details}
	s.events = append(s.events, e)
	if over := len(s.events) - s.cfg.MaxEvents; over > 0 {
		s.events = append([]Event(nil), s.events[over:]...)
	}
	s.pending = append(s.pending, e)
	s.observeIncident(e)
	s.alerter.Send(e)
}

// Events returns up to limit most recent events, newest first, optionally filtered by subject.
func (s *Store) Events(limit int, subject string) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eventsLocked(limit, subject)
}

func (s *Store) eventsLocked(limit int, subject string) []Event {
	out := []Event{}
	for i := len(s.events) - 1; i >= 0 && len(out) < limit; i-- {
		e := s.events[i]
		if subject == "" || e.Subject == subject || (e.Kind == "link" && linkTouches(e.Subject, subject)) {
			out = append(out, e)
		}
	}
	return out
}

// Topology returns the most recently computed topology.
func (s *Store) Topology() Topology {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.topo
}

// NodeDetail returns the detail panel payload for a node (the local snapshot only for self).
func (s *Store) NodeDetail(id string) (NodeDetail, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := NodeDetail{Events: s.eventsLocked(50, id), Links: []LinkView{}}
	found := false
	for _, n := range s.topo.Nodes {
		if n.ID == id {
			d.Node, found = n, true
		}
	}
	if !found {
		return d, false
	}
	if d.Node.Self {
		d.Snapshot = s.snap
	}
	for _, l := range s.topo.Links {
		if l.Source == id || l.Target == id {
			d.Links = append(d.Links, l)
		}
	}
	return d, true
}

// ShortestPath computes the best path from src to dst in this node's view.
// metric is "cost" or "latency".
func (s *Store) ShortestPath(src, dst, metric string) (graph.Path, bool) {
	s.mu.Lock()
	g := s.byCost
	if metric == "latency" {
		g = s.byLatency
	}
	s.mu.Unlock()
	return g.ShortestPath(src, dst) // graphs are immutable once built
}

// LinkHistory returns samples over the last span (from SQLite when enabled,
// else the in-memory window).
func (s *Store) LinkHistory(id string, span time.Duration) []LinkSample {
	if h := s.history(); h != nil {
		if out, err := h.LinkHistory(id, span); err == nil {
			return out
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.linkHist[id]; ok {
		return r.items()
	}
	return []LinkSample{}
}

func (s *Store) NodeHistory(id string, span time.Duration) []NodeSample {
	if h := s.history(); h != nil {
		if out, err := h.NodeHistory(id, span); err == nil {
			return out
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.nodeHist[id]; ok {
		return r.items()
	}
	return []NodeSample{}
}

func (s *Store) history() *HistoryDB {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hist
}

// Subscribe registers a live-update channel; call the returned func to unsubscribe.
func (s *Store) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, 32)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

// StreamMessage is one Server-Sent Events payload.
type StreamMessage struct {
	Type     string    `json:"type"` // "topology" | "events"
	Topology *Topology `json:"topology,omitempty"`
	Events   []Event   `json:"events,omitempty"`
}

func (s *Store) broadcastLocked(msg StreamMessage) {
	b, err := json.Marshal(msg)
	if err != nil {
		return
	}
	for ch := range s.subs {
		select {
		case ch <- b:
		default: // slow client: drop this update rather than block
		}
	}
}

func set(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func updown(up bool) string {
	if up {
		return "up"
	}
	return "down"
}

func sev(good bool) string {
	if good {
		return "info"
	}
	return "warning"
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// ring is a fixed-size circular buffer.
type ring[T any] struct {
	buf  []T
	next int
	full bool
}

func newRing[T any](n int) *ring[T] { return &ring[T]{buf: make([]T, n)} }

func (r *ring[T]) add(v T) {
	r.buf[r.next] = v
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
}

func (r *ring[T]) items() []T {
	if !r.full {
		return append([]T(nil), r.buf[:r.next]...)
	}
	return append(append([]T(nil), r.buf[r.next:]...), r.buf[:r.next]...)
}

// routeChanged records a route change. Changes separated by more than 3s of
// quiet belong to different events, so the open window is reported first
// instead of stretching one measurement over unrelated changes.
func (s *Store) routeChanged(t time.Time) {
	c := &s.conv
	if c.pending {
		last := c.trigger
		if c.lastRouteChange.After(last) {
			last = c.lastRouteChange
		}
		if t.Sub(last) > 3*time.Second {
			s.finishConvergence()
		}
	}
	c.route(t)
}

// SetPositions applies live positions (e.g. from GPS) keyed by node name.
// They override the registry and show up on the next recompute.
func (s *Store) SetPositions(p map[string]model.Position) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range p {
		s.livePos[k] = v
	}
}

// Positions returns the current live positions.
func (s *Store) Positions() map[string]model.Position {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]model.Position, len(s.livePos))
	for k, v := range s.livePos {
		out[k] = v
	}
	return out
}
