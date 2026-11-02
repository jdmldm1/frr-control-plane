package agent

import (
	"fmt"
	"math"
	"strings"

	"frr-control-plane/internal/model"
)

type adjacency struct {
	peerAddr, peerRID, proto string
	up                       bool
	reason, note             string
	cost, reverseCost        float64
	uptime                   float64
	ifname                   string
	bfd                      *model.BFDPeer
	bgp                      *model.BGPDetail
}

func (v *view) interfaceCost(name string) float64 {
	for _, i := range v.snap.Interfaces {
		if i.Name == name && i.OSPFCost > 0 {
			return float64(i.OSPFCost)
		}
	}
	return defaultOSPFCost
}

func (v *view) advertisedCost(rid, ifAddr string) float64 {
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

// A peer that has never answered runs no agent, so silence is not evidence of loss.
func (v *view) probeFor(a adjacency) (model.Probe, bool) {
	if p, ok := v.probes[a.peerAddr]; ok {
		return p, p.Received > 0 || v.s.answered[a.peerAddr]
	}
	for addr, p := range v.probes {
		if p.Kind != "link" || v.addr[addr] != a.peerRID {
			continue
		}
		if i := ifaceFor(v.snap, addr); i != nil && i.Name == a.ifname {
			return p, true
		}
	}
	return model.Probe{}, false
}

func (v *view) bfdFor(peer, ifname string) *model.BFDPeer {
	if b, ok := v.bfd[peer]; ok {
		return &b
	}
	if ifname == "" {
		return nil
	}
	for _, b := range v.snap.BFDPeers {
		if b.Interface == ifname && strings.HasPrefix(b.Peer, "fe80") {
			return &b
		}
	}
	return nil
}

func setMeasurements(out, in *LinkView, p model.Probe) {
	forward, reverse := p.LossPct, p.LossPct
	if p.ForwardLossPct != nil {
		forward = *p.ForwardLossPct
	}
	if p.ReverseLossPct != nil {
		reverse = *p.ReverseLossPct
	}
	out.LossPct, in.LossPct = &forward, &reverse
	if p.Received == 0 {
		return
	}
	rtt, jitter := p.LatencyMs, p.JitterMs
	out.LatencyMs, in.LatencyMs = &rtt, &rtt
	out.JitterMs, in.JitterMs = &jitter, &jitter
	if p.ForwardMs != nil {
		oneWay := *p.ForwardMs
		back := math.Max(round2(rtt-oneWay), 0)
		out.OneWayMs, in.OneWayMs = &oneWay, &back
	}
}

func (v *view) addLocal(a adjacency) {
	if a.peerRID == "" {
		a.peerRID = v.addr[a.peerAddr]
	}
	if a.peerRID == "" || a.peerRID == v.selfRID {
		return
	}
	if iface := ifaceFor(v.snap, a.peerAddr); iface != nil {
		if a.ifname == "" {
			a.ifname = iface.Name
		}
		if !iface.Up {
			a.up, a.reason = false, "interface "+iface.Name+" down"
		}
	}
	var bfd *BFDInfo
	if a.bfd != nil {
		bfd = bfdInfo(*a.bfd)
		if a.up && a.bfd.Status == "down" {
			a.up, a.reason = false, "BFD down"
		}
	}
	if !a.up {
		a.uptime = 0
	}
	if a.reverseCost <= 0 {
		a.reverseCost = a.cost
	}

	self, peer := v.s.self, v.name(a.peerRID)
	out := LinkView{ID: linkID(self, peer, a.proto), Source: self, Target: peer, Protocol: a.proto, Seen: SeenLocal,
		Cost: a.cost, Interface: a.ifname, PeerAddress: a.peerAddr, UptimeSec: a.uptime, BFD: bfd, BGP: a.bgp, Note: a.note,
		ThroughputBps: v.s.txBps[a.ifname]}
	in := out
	in.ID, in.Source, in.Target = linkID(peer, self, a.proto), peer, self
	in.Cost, in.ThroughputBps = a.reverseCost, v.s.rxBps[a.ifname]
	if p, ok := v.probeFor(a); ok {
		setMeasurements(&out, &in, p)
	}
	out.State, out.Reason = v.s.classify(a.up, a.reason, out.LatencyMs, out.OneWayMs, out.LossPct)
	in.State, in.Reason = v.s.classify(a.up, a.reason, in.LatencyMs, in.OneWayMs, in.LossPct)
	v.add(out)
	v.add(in)
}

func (v *view) localLinks() {
	v.ospfAdjacencies()
	v.ospf6Adjacencies()
	v.isisAdjacencies()
	v.ripAdjacencies()
	v.tableAdjacencies()
	v.bgpAdjacencies()
	v.staticAdjacencies()
}

func (v *view) ospfAdjacencies() {
	for _, n := range v.snap.OSPFNeighbors {
		reason := ""
		if !n.Full() {
			reason = "OSPF adjacency " + n.State
		}
		v.addLocal(adjacency{peerAddr: n.Address, peerRID: n.RouterID, proto: "ospf", up: n.Full(), reason: reason,
			cost: v.interfaceCost(n.Interface), reverseCost: v.advertisedCost(n.RouterID, n.Address),
			uptime: n.UptimeSec, ifname: n.Interface, bfd: v.bfdFor(n.Address, "")})
	}
}

func (v *view) ospf6Adjacencies() {
	for _, n := range v.snap.OSPF6Neighbors {
		peerAddr := v.ipv4PeerOn(n.RouterID, n.Interface)
		if peerAddr == "" {
			continue
		}
		reason := ""
		if !n.Full() {
			reason = "OSPFv3 adjacency " + n.State
		}
		v.addLocal(adjacency{peerAddr: peerAddr, peerRID: n.RouterID, proto: "ospf6", up: n.Full(), reason: reason,
			cost: v.interfaceCost(n.Interface), uptime: n.UptimeSec, ifname: n.Interface, bfd: v.bfdFor("", n.Interface)})
	}
}

func (v *view) isisAdjacencies() {
	for _, n := range v.snap.ISISNeighbors {
		if n.Address == "" {
			continue
		}
		reason := ""
		if !n.Up() {
			reason = "IS-IS adjacency " + n.State
		}
		v.addLocal(adjacency{peerAddr: n.Address, peerRID: v.isis[n.System], proto: "isis", up: n.Up(), reason: reason,
			cost: v.isisCost(n.System), ifname: n.Interface, bfd: v.bfdFor(n.Address, "")})
	}
}

func (v *view) isisCost(neighbor string) float64 {
	for _, r := range v.snap.ISISRouters {
		if r.RouterID != v.selfRID {
			continue
		}
		for i, name := range r.Neighbors {
			if name == neighbor && r.Metrics[i] > 0 {
				return float64(r.Metrics[i])
			}
		}
	}
	return defaultOSPFCost
}

func (v *view) ripAdjacencies() {
	for _, s := range v.snap.RIPSources {
		v.addLocal(adjacency{peerAddr: s.Address, proto: "rip", up: true, cost: 1, bfd: v.bfdFor(s.Address, "")})
	}
}

func (v *view) tableAdjacencies() {
	for _, s := range tableSessions(v.snap) {
		if s.Peer == "" {
			continue
		}
		reason := ""
		if !s.Up {
			reason = s.Protocol + " session " + s.State
		}
		v.addLocal(adjacency{peerAddr: s.Peer, peerRID: s.RouterID, proto: strings.ToLower(s.Protocol), up: s.Up, reason: reason, cost: defaultOSPFCost})
	}
}

func (v *view) ipv4PeerOn(rid, ifname string) string {
	for addr, owner := range v.addr {
		if owner != rid || isV6(addr) {
			continue
		}
		if i := ifaceFor(v.snap, addr); i != nil && i.Name == ifname {
			return addr
		}
	}
	return ""
}

func (v *view) bgpAdjacencies() {
	for _, p := range v.snap.BGPPeers {
		reason, proto := "", "bgp"
		if !p.Established() {
			reason = "BGP session " + p.State
		}
		if isV6(p.Address) {
			proto = "bgp6"
		}
		v.addLocal(adjacency{peerAddr: p.Address, peerRID: p.RouterID, proto: proto, up: p.Established(), reason: reason,
			cost: v.s.cfg.BGPCost, uptime: p.UptimeSec, bfd: v.bfdFor(p.Address, ""), bgp: p.Detail})
	}
}

func (v *view) staticAdjacencies() {
	for _, r := range v.snap.Routes {
		if r.Protocol != "static" {
			continue
		}
		proto := "static"
		if destination, _, _ := strings.Cut(r.Prefix, "/"); isV6(destination) {
			proto = "static6"
		}
		for _, nh := range r.NextHops {
			if nh.IP == "" {
				continue
			}
			a := adjacency{peerAddr: nh.IP, proto: proto, up: nh.Active, cost: v.s.cfg.StaticCost, ifname: nh.Interface}
			switch {
			case !nh.Active:
				a.reason = "static next hop unreachable"
			case !r.Selected:
				a.note = fmt.Sprintf("standby: floating static (distance %d) not in use", r.Distance)
			}
			v.addLocal(a)
		}
	}
}
