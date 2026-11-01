package agent

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"

	"frr-control-plane/internal/graph"
	"frr-control-plane/internal/model"
)

func (s *Store) recomputeLocked(now time.Time) {
	v := newView(s)
	v.discover()
	s.rememberRouters(v, now)
	v.localLinks()
	v.lsdbLinks()
	v.isisLinks()
	v.routeLinks()
	s.mergeLinks(v, now)

	links := s.sortedLinks()
	s.buildGraphs(v, links)
	nodes := s.refreshNodes(v)
	nodeRows, linkRows := s.recordHistory(now, nodes, links)

	s.checkConvergence(now)
	s.updateIncidents(now, links, nodes)
	s.publish(now, nodes, links, nodeRows, linkRows)
}

func (s *Store) rememberRouters(v *view, now time.Time) {
	for rid, r := range v.routers {
		if !r.sources["remembered"] && rid != v.selfRID {
			s.known[rid] = &knownRouter{hostname: r.hostname, lastSeen: now}
		}
	}
	for rid, k := range s.known {
		if now.Sub(k.lastSeen) > s.cfg.ForgetAfter {
			delete(s.known, rid)
		}
	}
	s.addrNames = make(map[string]string, len(v.addr))
	for addr, rid := range v.addr {
		s.addrNames[addr] = v.name(rid)
	}
}

func (l LinkView) withdrawn() LinkView {
	l.State, l.ThroughputBps, l.UptimeSec = StateDown, 0, 0
	l.LatencyMs, l.OneWayMs, l.JitterMs, l.LossPct = nil, nil, nil, nil
	l.Reason, l.Note = "no longer reported", ""
	if l.Seen == SeenLSDB {
		l.Reason = "withdrawn from the OSPF database"
	}
	return l
}

func (s *Store) mergeLinks(v *view, now time.Time) {
	for id, l := range v.links {
		ls, known := s.links[id]
		if !known {
			l.LastChange = now
			s.links[id] = &linkState{view: l, lastSeen: now}
			if l.Seen != SeenRoute {
				s.event(id, "link", "link-discovered", sev(l.State != StateDown), fmt.Sprintf("link discovered via %s (%s)", l.Seen, l.State))
			}
			continue
		}
		l.Flaps, l.LastChange = ls.view.Flaps, ls.view.LastChange
		s.transition(ls, &l, now)
		ls.view, ls.lastSeen = l, now
	}
	for id, ls := range s.links {
		if _, present := v.links[id]; present {
			continue
		}
		if ls.view.Seen == SeenRoute || now.Sub(ls.lastSeen) > s.cfg.ForgetAfter {
			delete(s.links, id)
			delete(s.linkHist, id)
			continue
		}
		gone := ls.view.withdrawn()
		s.transition(ls, &gone, now)
		ls.view = gone
	}
}

func (s *Store) sortedLinks() []LinkView {
	links := make([]LinkView, 0, len(s.links))
	for _, ls := range s.links {
		links = append(links, ls.view)
	}
	sort.Slice(links, func(a, b int) bool { return links[a].ID < links[b].ID })
	return links
}

func latencyWeight(l LinkView) float64 {
	switch {
	case l.OneWayMs != nil:
		return math.Max(*l.OneWayMs, 0.01)
	case l.LatencyMs != nil:
		return math.Max(*l.LatencyMs/2, 0.01)
	}
	return 1
}

func (s *Store) buildGraphs(v *view, links []LinkView) {
	byCost, byLatency := graph.New(), graph.New()
	for rid := range v.routers {
		byCost.AddNode(v.name(rid))
		byLatency.AddNode(v.name(rid))
	}
	for _, l := range links {
		if l.State == StateDown || l.Seen == SeenLocal && l.Note != "" {
			continue
		}
		byCost.AddEdge(graph.Edge{From: l.Source, To: l.Target, Weight: l.Cost, ID: l.ID})
		byLatency.AddEdge(graph.Edge{From: l.Source, To: l.Target, Weight: latencyWeight(l), ID: l.ID})
	}
	s.byCost, s.byLatency = byCost, byLatency
}

var nodeSeverity = map[string]string{StatusHealthy: "info", StatusDegraded: "warning", StatusDown: "error"}

func (s *Store) trackNodeStatus(nv *NodeView) {
	prev, seen := s.nodeStatus[nv.ID]
	flapping := prev != StatusDown && nv.Status != StatusDown
	// healthy <-> degraded must hold for two polls, or a latency near the threshold flaps.
	if seen && prev != nv.Status && flapping && s.statusCandidate[nv.ID] != nv.Status {
		s.statusCandidate[nv.ID] = nv.Status
		nv.Status = prev
	} else {
		delete(s.statusCandidate, nv.ID)
	}
	if seen && prev != nv.Status && nv.Status != StatusUnknown && prev != StatusUnknown {
		detail := fmt.Sprintf("%s -> %s", prev, nv.Status)
		if len(nv.Reasons) > 0 {
			detail += " (" + strings.Join(nv.Reasons, "; ") + ")"
		}
		s.event(nv.ID, "node", "node-status", nodeSeverity[nv.Status], detail)
	}
	s.nodeStatus[nv.ID] = nv.Status
}

func (s *Store) refreshNodes(v *view) []NodeView {
	nodes := make([]NodeView, 0, len(v.routers))
	s.targets = s.targets[:0]
	for rid, r := range v.routers {
		nv := v.nodeView(r)
		if !nv.Self {
			s.targets = append(s.targets, model.ProbeTarget{Node: nv.ID, Address: rid})
			if lo6 := v.lo6[rid]; lo6 != "" {
				s.targets = append(s.targets, model.ProbeTarget{Node: nv.ID, Address: lo6})
			}
			s.trackNodeStatus(&nv)
		}
		nodes = append(nodes, nv)
	}
	sort.Slice(nodes, func(a, b int) bool {
		if nodes[a].Self != nodes[b].Self {
			return nodes[a].Self
		}
		return nodes[a].ID < nodes[b].ID
	})
	sort.Slice(s.targets, func(a, b int) bool { return s.targets[a].Address < s.targets[b].Address })
	return nodes
}

func ringFor[T any](rings map[string]*ring[T], id string, size int) *ring[T] {
	r, ok := rings[id]
	if !ok {
		r = newRing[T](size)
		rings[id] = r
	}
	return r
}

func (s *Store) recordHistory(now time.Time, nodes []NodeView, links []LinkView) ([]NodeSampleRow, []LinkSampleRow) {
	var nodeRows []NodeSampleRow
	for _, n := range nodes {
		sample := NodeSample{Time: now.UTC(), Health: n.Health, RouteCount: n.RouteCount, LatencyMs: n.ProbeLatency}
		ringFor(s.nodeHist, n.ID, s.cfg.HistorySize).add(sample)
		nodeRows = append(nodeRows, NodeSampleRow{n.ID, sample})
	}
	var linkRows []LinkSampleRow
	for _, l := range links {
		sample := LinkSample{Time: now.UTC(), State: l.State, LatencyMs: l.LatencyMs, OneWayMs: l.OneWayMs,
			JitterMs: l.JitterMs, LossPct: l.LossPct, ThroughputBps: l.ThroughputBps}
		ringFor(s.linkHist, l.ID, s.cfg.HistorySize).add(sample)
		if l.Seen != SeenRoute {
			linkRows = append(linkRows, LinkSampleRow{l.ID, sample})
		}
	}
	return nodeRows, linkRows
}

func (s *Store) openIncidents() int {
	open := 0
	for _, inc := range s.incidents {
		if inc.Status != incidentResolved {
			open++
		}
	}
	return open
}

func (s *Store) publish(now time.Time, nodes []NodeView, links []LinkView, nodeRows []NodeSampleRow, linkRows []LinkSampleRow) {
	timing := "poll"
	if s.kernelTimed {
		timing = "kernel"
	}
	s.topo = Topology{Self: s.self, FRRVersion: s.snap.Version, GeneratedAt: now.UTC(), Nodes: nodes, Links: links, Config: s.cfg,
		LastConvergenceMs: s.conv.lastMs, ConvergenceTiming: timing, OpenIncidents: s.openIncidents()}
	topo := s.topo
	s.broadcastLocked(StreamMessage{Type: "topology", Topology: &topo})

	if s.hist != nil {
		err := s.hist.write(now, nodeRows, linkRows, s.pending, s.dirtyIncidentList(), &topo)
		if err != nil && now.Sub(s.histErr) > time.Minute {
			s.histErr = now
			log.Printf("history: %v", err)
		}
	} else {
		s.frames.add(topo)
		clear(s.dirtyIncidents)
	}
	if len(s.pending) > 0 {
		s.broadcastLocked(StreamMessage{Type: "events", Events: s.pending})
		s.pending = nil
	}
}
