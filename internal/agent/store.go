package agent

import (
	"fmt"
	"sync"
	"time"

	"frr-control-plane/internal/graph"
	"frr-control-plane/internal/model"
)

type linkState struct {
	view     LinkView
	lastSeen time.Time
}

type knownRouter struct {
	hostname string
	lastSeen time.Time
}

type Store struct {
	mu   sync.Mutex
	cfg  Config
	self string
	now  func() time.Time

	snap     *model.Snapshot
	received time.Time
	txBps    map[string]float64
	rxBps    map[string]float64
	peakBps  map[string]float64
	baseline int64
	fleet    *Fleet

	topo      Topology
	links     map[string]*linkState
	known     map[string]*knownRouter
	answered  map[string]bool
	addrNames map[string]string
	targets   []model.ProbeTarget
	byCost    *graph.Digraph
	byLatency *graph.Digraph

	events  []Event
	nextID  int64
	pending []Event

	nodeHist map[string]*ring[NodeSample]
	linkHist map[string]*ring[LinkSample]
	frames   *ring[Topology]

	nodeStatus      map[string]string
	statusCandidate map[string]string

	conv        convergence
	kernelTimed bool

	configs        []ConfigVersion
	incidents      []*Incident
	nextIncident   int64
	dirtyIncidents map[int64]bool

	hist    *HistoryDB
	histErr time.Time
	alerter *Alerter
	tracer  Tracer
	subs    map[chan []byte]struct{}
}

func NewStore(cfg Config, self string) *Store {
	return &Store{
		cfg: cfg, self: self, now: time.Now,
		links: map[string]*linkState{}, known: map[string]*knownRouter{}, peakBps: map[string]float64{}, answered: map[string]bool{},
		byCost: graph.New(), byLatency: graph.New(),
		nodeHist: map[string]*ring[NodeSample]{}, linkHist: map[string]*ring[LinkSample]{},
		frames:     newRing[Topology](cfg.HistorySize),
		nodeStatus: map[string]string{}, statusCandidate: map[string]string{},
		dirtyIncidents: map[int64]bool{}, subs: map[chan []byte]struct{}{},
	}
}

func (s *Store) UseHistory(h *HistoryDB) error {
	events, err := h.RecentEvents(s.cfg.MaxEvents)
	if err != nil {
		return err
	}
	configs, err := h.loadConfigs()
	if err != nil {
		return err
	}
	incidents, err := h.loadIncidents()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hist, s.events, s.configs, s.incidents = h, events, configs, incidents
	fmt.Sscan(h.loadMeta(baselineKey), &s.baseline)
	if n := len(events); n > 0 {
		s.nextID = events[n-1].ID
	}
	if n := len(incidents); n > 0 {
		s.nextIncident = incidents[n-1].ID
	}
	return nil
}

func (s *Store) UseFleet(f *Fleet) { s.fleet = f }

func (s *Store) UseAlerter(a *Alerter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.alerter = a
}

func (s *Store) Ingest(snap model.Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if snap.Hostname != "" {
		s.self = snap.Hostname
	}
	if s.snap == nil {
		s.event(s.self, "node", "agent-start", "info", "first snapshot collected")
		s.trackConfig(snap.Config, now)
		s.txBps, s.rxBps = map[string]float64{}, map[string]float64{}
	} else {
		s.trackConfig(snap.Config, now)
		s.diffSnapshots(s.snap, &snap)
		s.txBps, s.rxBps = rates(s.snap, &snap)
		s.trackPeaks()
	}
	for _, p := range snap.Probes {
		if p.Received > 0 {
			s.answered[p.Address] = true
		}
	}
	s.snap, s.received = &snap, now
	s.recomputeLocked(now)
}

func rates(prev, cur *model.Snapshot) (tx, rx map[string]float64) {
	tx, rx = map[string]float64{}, map[string]float64{}
	seconds := cur.Timestamp.Sub(prev.Timestamp).Seconds()
	if seconds <= 0 {
		return
	}
	before := map[string]model.Interface{}
	for _, i := range prev.Interfaces {
		before[i.Name] = i
	}
	for _, i := range cur.Interfaces {
		p, ok := before[i.Name]
		if !ok {
			continue
		}
		if i.TxBytes >= p.TxBytes {
			tx[i.Name] = float64(i.TxBytes-p.TxBytes) * 8 / seconds
		}
		if i.RxBytes >= p.RxBytes {
			rx[i.Name] = float64(i.RxBytes-p.RxBytes) * 8 / seconds
		}
	}
	return
}

func (s *Store) ProbeTargets() []model.ProbeTarget {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.ProbeTarget(nil), s.targets...)
}

func (s *Store) Topology() Topology {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.topo
}

func (s *Store) NodeDetail(id string) (NodeDetail, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	detail := NodeDetail{Events: s.eventsLocked(50, id), Links: []LinkView{}}
	found := false
	for _, n := range s.topo.Nodes {
		if n.ID == id {
			detail.Node, found = n, true
		}
	}
	if !found {
		return detail, false
	}
	if detail.Node.Self {
		detail.Snapshot = s.snap
	}
	for _, l := range s.topo.Links {
		if l.Source == id || l.Target == id {
			detail.Links = append(detail.Links, l)
		}
	}
	return detail, true
}

func (s *Store) ShortestPath(src, dst, metric string) (graph.Path, bool) {
	s.mu.Lock()
	g := s.byCost
	if metric == "latency" {
		g = s.byLatency
	}
	s.mu.Unlock()
	return g.ShortestPath(src, dst)
}
