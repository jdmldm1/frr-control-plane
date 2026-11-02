package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"frr-control-plane/internal/model"
)

func (sim *Simulator) snapshot(i int, now time.Time) model.Snapshot {
	n := sim.nodes[i]
	s := model.Snapshot{Node: n.name, Timestamp: now.UTC(), RouterID: n.rid, Hostname: n.name,
		IntervalSec: sim.interval.Seconds(), Daemons: n.daemons}
	s.Interfaces = []model.Interface{{Name: "lo", Up: true, MTU: 65536, Addresses: []string{"127.0.0.1/8", n.rid + "/32"}}}
	s.Routes = []model.Route{{Prefix: n.rid + "/32", Protocol: "connected", Selected: true, Interface: "lo", Connected: true}}

	sim.addAttachedLinks(&s, i, now)
	sim.addRemoteRouters(&s, i, now)
	if set(n.daemons)["ospfd"] {
		s.OSPFRouters, s.OSPFNetworks = sim.lsdb(i, now)
		s.OSPFLSACount = len(s.OSPFRouters) + len(s.OSPFNetworks)
	}
	s.Config = sim.config(i)
	return s
}

func (sim *Simulator) addAttachedLinks(s *model.Snapshot, i int, now time.Time) {
	eth := 0
	for _, l := range sim.links {
		local, peer, peerIndex, attached := l.end(i)
		if !attached {
			continue
		}
		eth++
		ifname := fmt.Sprintf("eth%d", eth)
		down := sim.linkDown(l, now)
		sent, received := l.bytesAB, l.bytesBA
		if i == l.b {
			sent, received = received, sent
		}
		ospfCost := 0
		if l.proto == "ospf" {
			ospfCost = l.cost
		}
		s.Interfaces = append(s.Interfaces, model.Interface{Name: ifname, Up: !l.down, MTU: 1500, Addresses: []string{local + "/24"},
			OSPFCost: ospfCost, SpeedMbps: 1000, TxBytes: sent, RxBytes: received, TxPackets: sent / 1200, RxPackets: received / 1200})
		if !l.down {
			s.Routes = append(s.Routes, model.Route{Prefix: fmt.Sprintf("10.10.%d.0/24", l.subnet), Protocol: "connected",
				Selected: true, Interface: ifname, Connected: true})
		}

		peerNode := sim.nodes[peerIndex]
		switch l.proto {
		case "ospf":
			if !down {
				s.OSPFNeighbors = append(s.OSPFNeighbors, model.OSPFNeighbor{RouterID: peerNode.rid, State: "Full/DR",
					Address: peer, Interface: ifname, UptimeSec: 3600})
			}
		case "bgp":
			state, prefixes := "Established", len(sim.nodes)-1
			if down {
				state, prefixes = "Active", 0
			}
			s.BGPPeers = append(s.BGPPeers, model.BGPPeer{Address: peer, RouterID: peerNode.rid, Hostname: peerNode.name,
				RemoteAS: peerNode.as, State: state, PrefixesReceived: prefixes, UptimeSec: 3600})
		case "static":
			s.Routes = append(s.Routes, model.Route{Prefix: peerNode.rid + "/32", Protocol: "static", Selected: !down, Distance: 1,
				NextHop: peer, Interface: ifname, NextHops: []model.NextHop{{IP: peer, Interface: ifname, Active: !down}}})
		}
		s.Probes = append(s.Probes, sim.probe(peer, "link", []*simLink{l}, []int{i}, !down))
	}
}

func (sim *Simulator) addRemoteRouters(s *model.Snapshot, i int, now time.Time) {
	routing := sim.routingGraph(now)
	self := sim.nodes[i]
	for j, other := range sim.nodes {
		if j == i {
			continue
		}
		path, reachable := routing.ShortestPath(self.name, other.name)
		if !reachable || len(path.Edges) == 0 {
			s.Probes = append(s.Probes, model.Probe{Address: other.rid, Kind: "e2e", Sent: 5, LossPct: 100})
			continue
		}
		var hops []*simLink
		var from []int
		for k, edge := range path.Edges {
			hops = append(hops, sim.linkByID(edge))
			from = append(from, sim.index(path.Nodes[k]))
		}
		if !(hops[0].proto == "static" && len(hops) == 1) {
			_, nextHop, _, _ := hops[0].end(i)
			s.Routes = append(s.Routes, model.Route{Prefix: other.rid + "/32", Protocol: learnedVia(hops), Selected: true,
				Metric: int(path.Cost), NextHop: nextHop})
		}
		s.Probes = append(s.Probes, sim.probe(other.rid, "e2e", hops, from, now.After(other.failed)))
	}
}

func learnedVia(hops []*simLink) string {
	for _, h := range hops {
		if h.proto != "static" {
			return h.proto
		}
	}
	return "static"
}

func (sim *Simulator) probe(addr, kind string, hops []*simLink, from []int, alive bool) model.Probe {
	p := model.Probe{Address: addr, Kind: kind, Sent: 5, LossPct: 100}
	if !alive {
		return p
	}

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
			dr := fmt.Sprintf("10.10.%d.2", l.subnet)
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
			_, addr, _, _ := l.end(from)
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
