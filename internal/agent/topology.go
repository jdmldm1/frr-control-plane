package agent

import (
	"fmt"
	"log"
	"math"
	"net/netip"
	"sort"
	"strings"
	"time"

	"frr-metrics/internal/graph"
	"frr-metrics/internal/model"
)

func linkID(src, dst, proto string) string { return src + ">" + dst + ":" + proto }

func linkTouches(id, node string) bool {
	ends, _, _ := strings.Cut(id, ":")
	a, b, _ := strings.Cut(ends, ">")
	return a == node || b == node
}

type router struct {
	rid      string
	hostname string
	sources  map[string]bool
}

// view is the working state while building this node's picture of the network.
type view struct {
	s       *Store
	snap    *model.Snapshot
	selfRID string
	byRID   map[string]string // registry: router ID -> name
	lo6     map[string]string // router ID -> IPv6 loopback (registry)
	routers map[string]*router
	addr    map[string]string // interface or loopback address -> router ID
	probes  map[string]model.Probe
	bfd     map[string]model.BFDPeer // peer address -> session
	links   map[string]LinkView
}

func (v *view) router(rid, source, hostname string) {
	if rid == "" {
		return
	}
	r, ok := v.routers[rid]
	if !ok {
		r = &router{rid: rid, sources: map[string]bool{}}
		v.routers[rid] = r
	}
	r.sources[source] = true
	if r.hostname == "" {
		r.hostname = hostname
	}
}

// name resolves a router ID to a display name: self, registry, BGP hostname, router ID.
func (v *view) name(rid string) string {
	if rid == v.selfRID {
		return v.s.self
	}
	if n, ok := v.byRID[rid]; ok {
		return n
	}
	if r, ok := v.routers[rid]; ok && r.hostname != "" {
		return r.hostname
	}
	return rid
}

// hostAddr returns the address of a host route (/32 or /128).
func hostAddr(prefix string) (string, bool) {
	p, err := netip.ParsePrefix(prefix)
	if err != nil || p.Bits() != p.Addr().BitLen() {
		return "", false
	}
	return p.Addr().String(), true
}

func isV6(addr string) bool {
	ip, err := netip.ParseAddr(addr)
	return err == nil && ip.Is6() && !ip.Is4In6()
}

// ifaceFor returns the local interface whose subnet contains addr.
func ifaceFor(snap *model.Snapshot, addr string) *model.Interface {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return nil
	}
	for i := range snap.Interfaces {
		for _, a := range snap.Interfaces[i].Addresses {
			if p, err := netip.ParsePrefix(a); err == nil && p.Bits() < p.Addr().BitLen() && p.Contains(ip) {
				return &snap.Interfaces[i]
			}
		}
	}
	return nil
}

// bestRoute is the longest-prefix-match selected route for addr (default route excluded).
func bestRoute(routes []model.Route, addr string) *model.Route {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return nil
	}
	var best *model.Route
	bestBits := -1
	for i, r := range routes {
		if !r.Selected {
			continue
		}
		p, err := netip.ParsePrefix(r.Prefix)
		if err == nil && p.Bits() > 0 && p.Contains(ip) && p.Bits() > bestBits {
			best, bestBits = &routes[i], p.Bits()
		}
	}
	return best
}

// hops returns a route's active next-hop addresses (several for ECMP).
func hops(r model.Route) []model.NextHop {
	if len(r.NextHops) == 0 && r.NextHop != "" {
		return []model.NextHop{{IP: r.NextHop, Interface: r.Interface, Active: true}}
	}
	var out []model.NextHop
	for _, nh := range r.ActiveNextHops() {
		if nh.IP != "" {
			out = append(out, nh)
		}
	}
	return out
}

// discover collects every router this node knows about and maps addresses to them.
func (v *view) discover() {
	snap := v.snap
	v.router(v.selfRID, "self", "")
	for name, e := range v.s.registry {
		if name != v.s.self {
			v.router(e.RouterID, "registry", "")
		}
		if e.Loopback6 != "" {
			v.addr[e.Loopback6] = e.RouterID
		}
	}
	for _, i := range snap.Interfaces {
		for _, a := range i.Addresses {
			if p, err := netip.ParsePrefix(a); err == nil {
				v.addr[p.Addr().String()] = v.selfRID
			}
		}
	}
	for _, lsa := range snap.OSPFRouters {
		v.router(lsa.RouterID, "ospf", "")
		for _, l := range lsa.Links {
			if l.Type == "transit" || l.Type == "p2p" {
				v.addr[l.Data] = lsa.RouterID
			}
		}
	}
	for _, n := range snap.OSPFNeighbors {
		v.router(n.RouterID, "ospf", "")
		v.addr[n.Address] = n.RouterID
	}
	for _, n := range snap.OSPF6Neighbors {
		v.router(n.RouterID, "ospf6", "")
	}
	for _, p := range snap.BGPPeers {
		if p.RouterID != "" {
			v.router(p.RouterID, "bgp", p.Hostname)
			v.addr[p.Address] = p.RouterID
		}
	}
	// A static host route over a connected next hop: assume the /32 (or the
	// /128 mapped through the registry) is the neighbor's loopback, which is
	// how this lab and most labs use them.
	for _, r := range snap.Routes {
		if r.Protocol != "static" {
			continue
		}
		dst, ok := hostAddr(r.Prefix)
		if !ok {
			continue
		}
		rid := dst
		if isV6(dst) {
			if rid = v.addr[dst]; rid == "" {
				continue
			}
		}
		for _, nh := range r.NextHops {
			if nh.IP == "" || ifaceFor(snap, nh.IP) == nil {
				continue
			}
			if _, known := v.addr[nh.IP]; !known {
				v.addr[nh.IP] = rid
			}
			v.router(rid, "static", "")
		}
	}
	// Routers we route to are also known through the routing table.
	for rid := range v.routers {
		if rid != v.selfRID && bestRoute(snap.Routes, rid) != nil {
			v.routers[rid].sources["route"] = true
		}
	}
}

// ospfCost returns the metric rid advertises on the link whose interface address is ifAddr.
func (v *view) ospfCost(rid, ifAddr string) float64 {
	for _, lsa := range v.snap.OSPFRouters {
		if lsa.RouterID != rid {
			continue
		}
		for _, l := range lsa.Links {
			if l.Data == ifAddr && l.Metric > 0 {
				return float64(l.Metric)
			}
		}
	}
	return 0
}

func (v *view) add(l LinkView) {
	if _, ok := v.links[l.ID]; !ok {
		v.links[l.ID] = l
	}
}

// adjacency describes one of this node's sessions with a neighbor.
type adjacency struct {
	peerAddr, peerRID, proto string
	up                       bool
	reason, note             string
	cost, revCost, uptime    float64
	ifname                   string
	bfd                      *model.BFDPeer
}

// addLocal adds both directions of an adjacency of this node, measured locally:
// outbound from transmit counters, forward delay and forward loss; inbound
// from receive counters, reverse delay (RTT - forward) and reverse loss.
func (v *view) addLocal(a adjacency) {
	if a.peerRID == "" {
		a.peerRID = v.addr[a.peerAddr]
	}
	if a.peerRID == "" || a.peerRID == v.selfRID {
		return
	}
	iface := ifaceFor(v.snap, a.peerAddr)
	if a.ifname == "" && iface != nil {
		a.ifname = iface.Name
	}
	if iface != nil && !iface.Up {
		a.up, a.reason = false, "interface "+iface.Name+" down"
	}
	bfd := ""
	if a.bfd != nil {
		bfd = a.bfd.Status
		if a.up && bfd == "down" {
			a.up, a.reason = false, "BFD down"
		}
	}
	if !a.up {
		a.uptime = 0
	}
	if a.revCost <= 0 {
		a.revCost = a.cost
	}
	self, peer := v.s.self, v.name(a.peerRID)
	out := LinkView{ID: linkID(self, peer, a.proto), Source: self, Target: peer, Protocol: a.proto, Seen: SeenLocal,
		Cost: a.cost, Interface: a.ifname, PeerAddress: a.peerAddr, UptimeSec: a.uptime, BFD: bfd, Note: a.note,
		ThroughputBps: v.s.txBps[a.ifname]}
	in := out
	in.ID, in.Source, in.Target, in.Cost, in.ThroughputBps = linkID(peer, self, a.proto), peer, self, a.revCost, v.s.rxBps[a.ifname]
	p, ok := v.probes[a.peerAddr]
	if !ok {
		p, ok = v.sameLinkProbe(a.ifname, a.peerRID)
	}
	if ok {
		fl, rl := p.LossPct, p.LossPct
		if p.ForwardLossPct != nil {
			fl = *p.ForwardLossPct
		}
		if p.ReverseLossPct != nil {
			rl = *p.ReverseLossPct
		}
		out.LossPct, in.LossPct = &fl, &rl
		if p.Received > 0 {
			rtt, jit := p.LatencyMs, p.JitterMs
			out.LatencyMs, in.LatencyMs = &rtt, &rtt
			out.JitterMs, in.JitterMs = &jit, &jit
			if p.ForwardMs != nil {
				fwd := *p.ForwardMs
				rev := math.Max(math.Round((rtt-fwd)*100)/100, 0)
				out.OneWayMs, in.OneWayMs = &fwd, &rev
			}
		}
	}
	out.State, out.Reason = v.s.classify(a.up, a.reason, out.LatencyMs, out.OneWayMs, out.LossPct)
	in.State, in.Reason = v.s.classify(a.up, a.reason, in.LatencyMs, in.OneWayMs, in.LossPct)
	v.add(out)
	v.add(in)
}

// sameLinkProbe finds a probe to the same neighbor over the same interface,
// for sessions that are not probed themselves (OSPFv3 uses link-local peers).
func (v *view) sameLinkProbe(ifname, rid string) (model.Probe, bool) {
	for addr, p := range v.probes {
		if p.Kind == "link" && v.addr[addr] == rid {
			if i := ifaceFor(v.snap, addr); i != nil && i.Name == ifname {
				return p, true
			}
		}
	}
	return model.Probe{}, false
}

func (v *view) bfdFor(peer, ifname string) *model.BFDPeer {
	if b, ok := v.bfd[peer]; ok {
		return &b
	}
	if ifname != "" {
		// OSPFv3 sessions run between link-local addresses on the interface.
		for _, b := range v.snap.BFDPeers {
			if b.Interface == ifname && strings.HasPrefix(b.Peer, "fe80") {
				return &b
			}
		}
	}
	return nil
}

func (v *view) localLinks() {
	snap := v.snap
	costs := map[string]int{}
	for _, i := range snap.Interfaces {
		costs[i.Name] = i.OSPFCost
	}
	for _, n := range snap.OSPFNeighbors {
		c := float64(costs[n.Interface])
		if c <= 0 {
			c = 10
		}
		reason := ""
		if !n.Full() {
			reason = "OSPF adjacency " + n.State
		}
		v.addLocal(adjacency{peerAddr: n.Address, peerRID: n.RouterID, proto: "ospf", up: n.Full(), reason: reason,
			cost: c, revCost: v.ospfCost(n.RouterID, n.Address), uptime: n.UptimeSec, ifname: n.Interface,
			bfd: v.bfdFor(n.Address, "")})
	}
	for _, n := range snap.OSPF6Neighbors {
		reason := ""
		if !n.Full() {
			reason = "OSPFv3 adjacency " + n.State
		}
		// The peer address is not known (link-local); match by interface.
		peerAddr := ""
		for addr, rid := range v.addr {
			if rid == n.RouterID && !isV6(addr) {
				if i := ifaceFor(snap, addr); i != nil && i.Name == n.Interface {
					peerAddr = addr
				}
			}
		}
		if peerAddr == "" {
			continue
		}
		c := float64(costs[n.Interface])
		if c <= 0 {
			c = 10
		}
		v.addLocal(adjacency{peerAddr: peerAddr, peerRID: n.RouterID, proto: "ospf6", up: n.Full(), reason: reason,
			cost: c, uptime: n.UptimeSec, ifname: n.Interface, bfd: v.bfdFor("", n.Interface)})
	}
	for _, p := range snap.BGPPeers {
		reason := ""
		if !p.Established() {
			reason = "BGP session " + p.State
		}
		proto := "bgp"
		if isV6(p.Address) {
			proto = "bgp6"
		}
		v.addLocal(adjacency{peerAddr: p.Address, peerRID: p.RouterID, proto: proto, up: p.Established(), reason: reason,
			cost: v.s.cfg.BGPCost, uptime: p.UptimeSec, bfd: v.bfdFor(p.Address, "")})
	}
	for _, r := range snap.Routes {
		if r.Protocol != "static" {
			continue
		}
		proto := "static"
		if isV6(r.Prefix[:strings.IndexByte(r.Prefix+"/", '/')]) {
			proto = "static6"
		}
		for _, nh := range r.NextHops {
			if nh.IP == "" {
				continue
			}
			// A floating static that lost to a better route is a healthy
			// standby, not a down link: it is up while its next hop resolves.
			up, reason, note := nh.Active, "", ""
			if !up {
				reason = "static next hop unreachable"
			} else if !r.Selected {
				note = fmt.Sprintf("standby: floating static (distance %d) not in use", r.Distance)
			}
			v.addLocal(adjacency{peerAddr: nh.IP, proto: proto, up: up, reason: reason, note: note,
				cost: v.s.cfg.StaticCost, ifname: nh.Interface})
		}
	}
}

// lsdbLinks adds OSPF adjacencies between other routers, as advertised.
func (v *view) lsdbLinks() {
	transitCost := func(rid, dr string) float64 {
		for _, lsa := range v.snap.OSPFRouters {
			if lsa.RouterID == rid {
				for _, l := range lsa.Links {
					if l.Type == "transit" && l.ID == dr {
						return float64(l.Metric)
					}
				}
			}
		}
		return 10
	}
	remote := func(a, b string, cost float64) {
		if a == b || a == v.selfRID || b == v.selfRID {
			return // adjacencies of this node come from local data
		}
		src, dst := v.name(a), v.name(b)
		v.add(LinkView{ID: linkID(src, dst, "ospf"), Source: src, Target: dst, Protocol: "ospf", Seen: SeenLSDB,
			State: StateUp, Cost: cost})
	}
	for _, n := range v.snap.OSPFNetworks {
		for _, a := range n.Routers {
			for _, b := range n.Routers {
				remote(a, b, transitCost(a, n.DR))
			}
		}
	}
	for _, lsa := range v.snap.OSPFRouters {
		for _, l := range lsa.Links {
			if l.Type == "p2p" {
				remote(lsa.RouterID, l.ID, float64(l.Metric))
			}
		}
	}
}

// routeLinks infers a hop for routers this node reaches through a neighbor
// when the view has no path from that neighbor to the destination that
// avoids this node (traffic sent to the neighbor does not come back). With
// ECMP every next hop gets its own inferred hop.
func (v *view) routeLinks() {
	g := graph.New()
	for _, l := range v.links {
		if l.State != StateDown && l.Source != v.s.self && l.Target != v.s.self {
			g.AddEdge(graph.Edge{From: l.Source, To: l.Target})
		}
	}
	for _, r := range v.snap.Routes {
		dstAddr, ok := hostAddr(r.Prefix)
		if !ok || !r.Selected {
			continue
		}
		dst := dstAddr
		if isV6(dstAddr) {
			dst = v.addr[dstAddr]
		}
		if v.routers[dst] == nil || dst == v.selfRID {
			continue
		}
		for _, nh := range hops(r) {
			via := v.addr[nh.IP]
			if via == "" || via == dst || via == v.selfRID {
				continue
			}
			src, to := v.name(via), v.name(dst)
			if !g.Reachable(src)[to] {
				cost := math.Max(float64(r.Metric), 1)
				v.add(LinkView{ID: linkID(src, to, "route"), Source: src, Target: to, Protocol: "route", Seen: SeenRoute,
					State: StateUp, Cost: cost, Note: fmt.Sprintf("%s route on %s", r.Protocol, v.s.self)})
			}
		}
	}
}

// classify applies the latency/loss thresholds on top of the protocol state.
// Latency is judged on the one-way delay (x2, to compare with the RTT
// threshold) when available, so an impairment in one direction degrades
// only that directed link.
func (s *Store) classify(up bool, reason string, rtt, oneWay, loss *float64) (string, string) {
	if !up {
		return StateDown, reason
	}
	if loss != nil && *loss >= s.cfg.DownLossPct {
		return StateDown, fmt.Sprintf("probe loss %.0f%%", *loss)
	}
	if loss != nil && *loss > s.cfg.DegradedLossPct {
		return StateDegraded, fmt.Sprintf("probe loss %.0f%%", *loss)
	}
	if oneWay != nil {
		if 2**oneWay > s.cfg.DegradedLatencyMs {
			return StateDegraded, fmt.Sprintf("one-way latency %.1f ms", *oneWay)
		}
	} else if rtt != nil && *rtt > s.cfg.DegradedLatencyMs {
		return StateDegraded, fmt.Sprintf("latency %.1f ms", *rtt)
	}
	return StateUp, ""
}

// recomputeLocked rebuilds this node's view, health and graphs, then broadcasts.
func (s *Store) recomputeLocked(now time.Time) {
	snap := s.snap
	v := &view{s: s, snap: snap, byRID: map[string]string{}, lo6: map[string]string{}, routers: map[string]*router{},
		addr: map[string]string{}, probes: map[string]model.Probe{}, bfd: map[string]model.BFDPeer{}, links: map[string]LinkView{}}
	for name, e := range s.registry {
		if e.RouterID != "" {
			v.byRID[e.RouterID] = name
			if e.Loopback6 != "" {
				v.lo6[e.RouterID] = e.Loopback6
			}
		}
	}
	v.selfRID = snap.RouterID
	if v.selfRID == "" {
		v.selfRID = s.registry[s.self].RouterID
	}
	if v.selfRID == "" {
		v.selfRID = "self"
	}
	for _, p := range snap.Probes {
		v.probes[p.Address] = p
	}
	for _, b := range snap.BFDPeers {
		if !strings.HasPrefix(b.Peer, "fe80") {
			v.bfd[b.Peer] = b
		}
	}
	v.discover()
	s.addrNames = make(map[string]string, len(v.addr))
	for a, rid := range v.addr {
		s.addrNames[a] = v.name(rid)
	}
	v.localLinks()
	v.lsdbLinks()
	v.routeLinks()

	// Merge with known links for state tracking, events and flaps.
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
		if _, ok := v.links[id]; ok {
			continue
		}
		if ls.view.Seen == SeenRoute || now.Sub(ls.lastSeen) > s.cfg.ForgetAfter {
			delete(s.links, id) // inferred hops simply disappear with their route
			delete(s.linkHist, id)
			continue
		}
		l := ls.view
		l.State, l.ThroughputBps, l.LatencyMs, l.OneWayMs, l.JitterMs, l.LossPct, l.UptimeSec = StateDown, 0, nil, nil, nil, nil, 0
		l.Reason, l.Note = "no longer reported", ""
		if l.Seen == SeenLSDB {
			l.Reason = "withdrawn from the OSPF database"
		}
		s.transition(ls, &l, now)
		ls.view = l
	}

	// Graphs over usable links.
	byCost, byLat := graph.New(), graph.New()
	links := make([]LinkView, 0, len(s.links))
	for _, ls := range s.links {
		links = append(links, ls.view)
	}
	sort.Slice(links, func(a, b int) bool { return links[a].ID < links[b].ID })
	for rid := range v.routers {
		byCost.AddNode(v.name(rid))
		byLat.AddNode(v.name(rid))
	}
	for _, l := range links {
		if l.State == StateDown || l.Note != "" && l.Seen == SeenLocal {
			continue // down, or a standby backup that carries no traffic
		}
		byCost.AddEdge(graph.Edge{From: l.Source, To: l.Target, Weight: l.Cost, ID: l.ID})
		lat := 1.0 // unknown latency (links not measured from here): assume 1 ms
		if l.OneWayMs != nil {
			lat = math.Max(*l.OneWayMs, 0.01)
		} else if l.LatencyMs != nil {
			lat = math.Max(*l.LatencyMs/2, 0.01)
		}
		byLat.AddEdge(graph.Edge{From: l.Source, To: l.Target, Weight: lat, ID: l.ID})
	}
	s.byCost, s.byLatency = byCost, byLat

	// Nodes, probe targets, status events and history.
	nodes := make([]NodeView, 0, len(v.routers))
	s.targets = s.targets[:0]
	var nodeRows []NodeSampleRow
	for rid, r := range v.routers {
		nv := v.nodeView(r)
		nodes = append(nodes, nv)
		if !nv.Self && rid != "" {
			s.targets = append(s.targets, model.ProbeTarget{Node: nv.ID, Address: rid})
			if lo6 := v.lo6[rid]; lo6 != "" {
				s.targets = append(s.targets, model.ProbeTarget{Node: nv.ID, Address: lo6})
			}
			prev, ok := s.nodeStatus[nv.ID]
			// Hysteresis: healthy <-> degraded must hold for two polls before it
			// counts (RTTs hovering at a threshold would flap). Down and recovery
			// from down are reported at once.
			if ok && prev != nv.Status && prev != StatusDown && nv.Status != StatusDown && s.statusCandidate[nv.ID] != nv.Status {
				s.statusCandidate[nv.ID] = nv.Status
				nv.Status = prev
			} else {
				delete(s.statusCandidate, nv.ID)
			}
			if ok && prev != nv.Status && nv.Status != StatusUnknown && prev != StatusUnknown {
				severity := map[string]string{StatusHealthy: "info", StatusDegraded: "warning", StatusDown: "error"}[nv.Status]
				detail := fmt.Sprintf("%s -> %s", prev, nv.Status)
				if len(nv.Reasons) > 0 {
					detail += " (" + strings.Join(nv.Reasons, "; ") + ")"
				}
				s.event(nv.ID, "node", "node-status", severity, detail)
			}
			s.nodeStatus[nv.ID] = nv.Status
		}
		sample := NodeSample{Time: now.UTC(), Health: nv.Health, RouteCount: nv.RouteCount, LatencyMs: nv.ProbeLatency}
		h, ok := s.nodeHist[nv.ID]
		if !ok {
			h = newRing[NodeSample](s.cfg.HistorySize)
			s.nodeHist[nv.ID] = h
		}
		h.add(sample)
		nodeRows = append(nodeRows, NodeSampleRow{nv.ID, sample})
	}
	sort.Slice(nodes, func(a, b int) bool {
		if nodes[a].Self != nodes[b].Self {
			return nodes[a].Self
		}
		return nodes[a].ID < nodes[b].ID
	})
	sort.Slice(s.targets, func(a, b int) bool { return s.targets[a].Address < s.targets[b].Address })
	var linkRows []LinkSampleRow
	for _, l := range links {
		sample := LinkSample{Time: now.UTC(), State: l.State, LatencyMs: l.LatencyMs, OneWayMs: l.OneWayMs,
			JitterMs: l.JitterMs, LossPct: l.LossPct, ThroughputBps: l.ThroughputBps}
		h, ok := s.linkHist[l.ID]
		if !ok {
			h = newRing[LinkSample](s.cfg.HistorySize)
			s.linkHist[l.ID] = h
		}
		h.add(sample)
		if l.Seen != SeenRoute {
			linkRows = append(linkRows, LinkSampleRow{l.ID, sample})
		}
	}

	s.checkConvergence(now)
	s.updateIncidents(now, links, nodes)

	timing := "poll"
	if s.kernelTimed {
		timing = "kernel"
	}
	open := 0
	for _, inc := range s.incidents {
		if inc.Status != "resolved" {
			open++
		}
	}
	s.topo = Topology{Self: s.self, GeneratedAt: now.UTC(), Nodes: nodes, Links: links, Config: s.cfg,
		LastConvergenceMs: s.conv.lastMs, ConvergenceTiming: timing, OpenIncidents: open}
	topo := s.topo
	s.broadcastLocked(StreamMessage{Type: "topology", Topology: &topo})
	if s.hist != nil {
		if err := s.hist.write(now, nodeRows, linkRows, s.pending, s.dirtyIncidentList(), &topo); err != nil && now.Sub(s.histErr) > time.Minute {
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

// transition records a state change on a link (events, flap count, convergence trigger).
func (s *Store) transition(ls *linkState, l *LinkView, now time.Time) {
	old := ls.view.State
	if old == l.State {
		return
	}
	l.LastChange = now
	if old != StateDown && l.State == StateDown {
		l.Flaps++
	}
	detail := fmt.Sprintf("%s -> %s", old, l.State)
	if l.Reason != "" {
		detail += " (" + l.Reason + ")"
	}
	severity := map[string]string{StateUp: "info", StateDegraded: "warning", StateDown: "error"}[l.State]
	s.event(l.ID, "link", "link-state", severity, detail)
	if old == StateDown || l.State == StateDown {
		s.conv.open(now)
	}
}

// checkConvergence closes a convergence window once routes have been quiet for 10s.
func (s *Store) checkConvergence(now time.Time) {
	c := &s.conv
	if !c.pending {
		return
	}
	last := c.trigger
	if c.lastRouteChange.After(last) {
		last = c.lastRouteChange
	}
	if now.Sub(last) < 10*time.Second {
		return
	}
	s.finishConvergence()
}

// finishConvergence closes the open window and reports it if routes changed.
func (s *Store) finishConvergence() {
	c := &s.conv
	c.pending = false
	if c.routeChanges == 0 || !c.lastRouteChange.After(c.trigger) && !c.lastRouteChange.Equal(c.trigger) {
		return // nothing was rerouted
	}
	ms := float64(c.lastRouteChange.Sub(c.trigger).Microseconds()) / 1000
	c.lastMs = &ms
	detail := fmt.Sprintf("routes converged %.1f ms after the topology change (%d route changes)", ms, c.routeChanges)
	if !s.kernelTimed {
		detail = fmt.Sprintf("routes converged %.0f ms after the topology change (polling precision)", ms)
		if ms == 0 {
			// Link change and route change showed up in the same poll.
			detail = "routes converged within one polling interval of the topology change"
		}
	}
	s.event(s.self, "node", "convergence", "info", detail)
}

func (v *view) routeInfo(addr string) *RouteInfo {
	r := bestRoute(v.snap.Routes, addr)
	if r == nil {
		return nil
	}
	ri := &RouteInfo{Prefix: r.Prefix, Protocol: r.Protocol, Metric: r.Metric}
	for _, nh := range hops(*r) {
		ri.NextHops = append(ri.NextHops, nh.IP)
		if via, ok := v.addr[nh.IP]; ok {
			ri.Vias = append(ri.Vias, v.name(via))
		}
	}
	return ri
}

func (v *view) nodeView(r *router) NodeView {
	s := v.s
	nv := NodeView{ID: v.name(r.rid), RouterID: r.rid, Self: r.rid == v.selfRID}
	for src := range r.sources {
		nv.Sources = append(nv.Sources, src)
	}
	sort.Strings(nv.Sources)
	if e, ok := s.registry[nv.ID]; ok {
		nv.Position = &model.Position{Lat: e.Lat, Lng: e.Lng}
	}
	if p, ok := s.livePos[nv.ID]; ok {
		nv.Position = &p
	}
	if nv.Self {
		if nv.Position == nil {
			nv.Position = v.snap.Position
		}
		v.selfHealth(&nv)
		return nv
	}
	nv.Route = v.routeInfo(r.rid)
	lo6 := v.lo6[r.rid]
	if lo6 != "" {
		nv.Route6 = v.routeInfo(lo6)
		if p, ok := v.probes[lo6]; ok {
			loss := p.LossPct
			nv.ProbeLoss6 = &loss
			if p.Received > 0 {
				lat := p.LatencyMs
				nv.ProbeLatency6 = &lat
			}
		}
	}
	p, probed := v.probes[r.rid]
	switch {
	case probed && p.Received > 0:
		lat, loss := p.LatencyMs, p.LossPct
		nv.ProbeLatency, nv.ProbeLoss, nv.ProbeOneWay = &lat, &loss, p.ForwardMs
		nv.Health = math.Round(100 - loss)
		nv.Status = StatusHealthy
		if loss > s.cfg.DegradedLossPct {
			nv.Status = StatusDegraded
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("end-to-end probe loss %.0f%%", loss))
		}
		if lat > s.cfg.DegradedE2ELatencyMs {
			nv.Status = StatusDegraded
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("end-to-end RTT %.1f ms", lat))
		}
	case probed:
		loss := p.LossPct
		nv.ProbeLoss = &loss
		nv.Status = StatusDown
		nv.Reasons = append(nv.Reasons, "end-to-end probe got no replies")
	case nv.Route != nil:
		nv.Status = StatusUnknown
		nv.Reasons = append(nv.Reasons, "routed but not probed yet")
	default:
		nv.Status = StatusDown
	}
	if nv.Route == nil {
		nv.Reasons = append(nv.Reasons, "no route to "+r.rid)
	}
	if nv.Status == StatusHealthy && nv.ProbeLoss6 != nil && *nv.ProbeLoss6 >= s.cfg.DownLossPct {
		nv.Status = StatusDegraded
		nv.Reasons = append(nv.Reasons, "IPv6 loopback unreachable")
	}
	return nv
}

// selfHealth scores this node from neighbors, link probes and daemons.
func (v *view) selfHealth(nv *NodeView) {
	s, snap := v.s, v.snap
	nv.Daemons = snap.Daemons
	if nv.Daemons == nil {
		nv.Daemons = []string{}
	}
	nv.LastSeen = s.received.UTC()
	for _, r := range snap.Routes {
		if r.Selected {
			nv.RouteCount++
		}
	}
	count := func(up bool) {
		nv.NeighborCount++
		if up {
			nv.NeighborsUp++
		}
	}
	for _, n := range snap.OSPFNeighbors {
		count(n.Full())
	}
	for _, n := range snap.OSPF6Neighbors {
		count(n.Full())
	}
	for _, p := range snap.BGPPeers {
		count(p.Established())
	}
	var lat, loss, fwd float64
	var nLat, nLoss, nFwd int
	synced, unsynced := 0, 0
	for _, p := range snap.Probes {
		switch p.Clock {
		case "synced":
			synced++
		case "unsynced":
			unsynced++
		}
		if p.Kind != "link" {
			continue
		}
		loss += p.LossPct
		nLoss++
		if p.Received > 0 {
			lat += p.LatencyMs
			nLat++
		}
		if p.ForwardMs != nil {
			fwd += *p.ForwardMs
			nFwd++
		}
	}
	switch {
	case unsynced > 0:
		nv.Clock = "unsynced"
		nv.Reasons = append(nv.Reasons, fmt.Sprintf("clock disagreement on %d probes: one-way delays hidden, round trip used", unsynced))
	case synced > 0:
		nv.Clock = "synced"
	}
	avgLoss := 0.0
	if nLoss > 0 {
		avgLoss = math.Round(loss/float64(nLoss)*10) / 10
		nv.ProbeLoss = &avgLoss
	}
	avgLat := 0.0
	if nLat > 0 {
		avgLat = math.Round(lat/float64(nLat)*100) / 100
		nv.ProbeLatency = &avgLat
	}
	if nFwd > 0 {
		f := math.Round(fwd/float64(nFwd)*100) / 100
		nv.ProbeOneWay = &f
	}

	// 40 points neighbors, 40 points probes, 20 points daemons/collection.
	score := 0.0
	if nv.NeighborCount == 0 {
		score += 40
	} else {
		score += 40 * float64(nv.NeighborsUp) / float64(nv.NeighborCount)
		if nv.NeighborsUp < nv.NeighborCount {
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("%d/%d neighbors up", nv.NeighborsUp, nv.NeighborCount))
		}
	}
	if nLoss == 0 {
		score += 40
	} else {
		ps := 40 * (1 - avgLoss/100)
		if avgLoss > s.cfg.DegradedLossPct {
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("link probe loss %.1f%%", avgLoss))
		}
		if avgLat > s.cfg.DegradedLatencyMs {
			ps *= 0.75
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("link probe RTT %.1f ms", avgLat))
		}
		score += ps
	}
	ds := 20.0
	if !set(snap.Daemons)["zebra"] {
		ds = 0
		nv.Reasons = append(nv.Reasons, "zebra not running")
	}
	for _, b := range snap.BFDPeers {
		if b.Status != "up" {
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("BFD %s on %s %s", b.Peer, b.Interface, b.Status))
		}
	}
	if len(snap.Errors) > 0 {
		ds = math.Max(ds-10, 0)
		nv.Reasons = append(nv.Reasons, fmt.Sprintf("%d collector errors", len(snap.Errors)))
	}
	score += ds
	nv.Health = math.Round(score)
	switch {
	case nv.Health >= 80:
		nv.Status = StatusHealthy
	case nv.Health >= 50:
		nv.Status = StatusDegraded
	default:
		nv.Status = StatusDown
	}
}

// Reachability lists this node's reachability toward every other known router.
func (s *Store) Reachability() Reachability {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := Reachability{Self: s.self, Rows: []ReachRow{}}
	if s.snap == nil {
		return r
	}
	reach := s.byCost.Reachable(s.self)
	probes := map[string]model.Probe{}
	for _, p := range s.snap.Probes {
		probes[p.Address] = p
	}
	for _, n := range s.topo.Nodes {
		if n.Self {
			continue
		}
		row := ReachRow{Node: n.ID, RouterID: n.RouterID, Route: n.Route, Route6: n.Route6, Graph: reach[n.ID]}
		if p, ok := probes[n.RouterID]; ok {
			got := p.Received > 0
			loss := p.LossPct
			row.Probed, row.LossPct, row.FwdLoss, row.RevLoss = &got, &loss, p.ForwardLossPct, p.ReverseLossPct
			if got {
				lat := p.LatencyMs
				row.LatencyMs, row.OneWayMs = &lat, p.ForwardMs
			}
		}
		if row.Probed != nil {
			row.Reachable = *row.Probed
		} else {
			row.Reachable = row.Route != nil
		}
		if e, ok := s.registry[n.ID]; ok && e.Loopback6 != "" {
			if p, ok := probes[e.Loopback6]; ok {
				got := p.Received > 0
				loss := p.LossPct
				row.Reachable6, row.Loss6Pct = &got, &loss
				if got {
					lat := p.LatencyMs
					row.Latency6Ms = &lat
				}
			}
		}
		r.Rows = append(r.Rows, row)
	}
	return r
}
