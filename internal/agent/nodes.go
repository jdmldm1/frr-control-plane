package agent

import (
	"fmt"
	"math"
	"time"

	"frr-control-plane/internal/model"
)

func (v *view) routeInfo(addr string) *RouteInfo {
	r := bestRoute(v.snap.Routes, addr)
	if r == nil {
		return nil
	}
	info := &RouteInfo{Prefix: r.Prefix, Protocol: r.Protocol, Metric: r.Metric}
	for _, nh := range hops(*r) {
		info.NextHops = append(info.NextHops, nh.IP)
		if via, ok := v.addr[nh.IP]; ok {
			info.Vias = append(info.Vias, v.name(via))
		}
	}
	return info
}

func (nv *NodeView) degrade(reason string) {
	nv.Status = StatusDegraded
	nv.Reasons = append(nv.Reasons, reason)
}

func (v *view) nodeView(r *router) NodeView {
	nv := NodeView{ID: v.name(r.rid), RouterID: r.rid, Self: r.rid == v.selfRID, Sources: sortedKeys(r.sources), Loopback6: v.lo6[r.rid]}
	v.ospfRole(&nv)
	switch {
	case nv.Self:
		nv.Loopback6 = loopbackOf(v.snap.Interfaces, true)
		v.selfHealth(&nv)
	case r.sources["remembered"] && len(r.sources) == 1:
		age := v.s.now().Sub(v.s.known[r.rid].lastSeen).Round(time.Second)
		nv.Status = StatusDown
		nv.Reasons = []string{fmt.Sprintf("no longer seen by FRR (last seen %s ago)", age)}
	default:
		v.remoteHealth(&nv)
	}
	return nv
}

func (v *view) ospfRole(nv *NodeView) {
	for _, lsa := range v.snap.OSPFRouters {
		if lsa.RouterID != nv.RouterID {
			continue
		}
		nv.OSPFAreas = lsa.Areas
		if lsa.ABR {
			nv.Roles = append(nv.Roles, "ABR")
		}
		if lsa.ASBR {
			nv.Roles = append(nv.Roles, "ASBR")
		}
	}
}

func (v *view) remoteHealth(nv *NodeView) {
	cfg := v.s.cfg
	nv.Route = v.routeInfo(nv.RouterID)
	if nv.Loopback6 != "" {
		nv.Route6 = v.routeInfo(nv.Loopback6)
		if p, ok := v.probes[nv.Loopback6]; ok {
			loss := p.LossPct
			nv.ProbeLoss6 = &loss
			if p.Received > 0 {
				rtt := p.LatencyMs
				nv.ProbeLatency6 = &rtt
			}
		}
	}

	p, probed := v.probes[nv.RouterID]
	loss := p.LossPct
	switch {
	case probed && p.Received > 0:
		rtt := p.LatencyMs
		nv.ProbeLatency, nv.ProbeLoss, nv.ProbeOneWay = &rtt, &loss, p.ForwardMs
		nv.Health, nv.Status = math.Round(100-loss), StatusHealthy
		if loss > cfg.DegradedLossPct {
			nv.degrade(fmt.Sprintf("end-to-end probe loss %.0f%%", loss))
		}
		if rtt > cfg.DegradedE2ELatencyMs {
			nv.degrade(fmt.Sprintf("end-to-end RTT %.1f ms", rtt))
		}
	case probed && nv.Route != nil && !v.s.answered[nv.RouterID]:
		nv.Status = StatusUnknown
		nv.Reasons = append(nv.Reasons, "routed, but no agent answers probes there")
	case probed:
		nv.ProbeLoss, nv.Status = &loss, StatusDown
		nv.Reasons = append(nv.Reasons, "end-to-end probe got no replies")
	case nv.Route != nil:
		nv.Status = StatusUnknown
		nv.Reasons = append(nv.Reasons, "routed but not probed yet")
	default:
		nv.Status = StatusDown
	}
	if nv.Route == nil {
		nv.Reasons = append(nv.Reasons, "no route to "+nv.RouterID)
	}
	if nv.Status == StatusHealthy && nv.ProbeLoss6 != nil && *nv.ProbeLoss6 >= cfg.DownLossPct {
		nv.degrade("IPv6 loopback unreachable")
	}
}

type mean struct {
	sum float64
	n   int
}

func (m *mean) add(x float64) {
	m.sum += x
	m.n++
}

func (m mean) rounded(places int) *float64 {
	if m.n == 0 {
		return nil
	}
	scale := math.Pow(10, float64(places))
	v := math.Round(m.sum/float64(m.n)*scale) / scale
	return &v
}

func orZero(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func clockState(probes []model.Probe) (state string, unsynced int) {
	synced := 0
	for _, p := range probes {
		switch p.Clock {
		case "synced":
			synced++
		case "unsynced":
			unsynced++
		}
	}
	switch {
	case unsynced > 0:
		return "unsynced", unsynced
	case synced > 0:
		return "synced", 0
	}
	return "", 0
}

func (v *view) countNeighbors(nv *NodeView) {
	count := func(up bool) {
		nv.NeighborCount++
		if up {
			nv.NeighborsUp++
		}
	}
	for _, n := range v.snap.OSPFNeighbors {
		count(n.Full())
	}
	for _, n := range v.snap.OSPF6Neighbors {
		count(n.Full())
	}
	for _, n := range v.snap.ISISNeighbors {
		count(n.Up())
	}
	for _, s := range tableSessions(v.snap) {
		count(s.Up)
	}
	for _, p := range v.snap.BGPPeers {
		count(p.Established())
	}
}

func (v *view) selfHealth(nv *NodeView) {
	cfg, snap := v.s.cfg, v.snap
	nv.Daemons = snap.Daemons
	if nv.Daemons == nil {
		nv.Daemons = []string{}
	}
	nv.LastSeen = v.s.received.UTC()
	for _, r := range snap.Routes {
		if r.Selected {
			nv.RouteCount++
		}
	}
	v.countNeighbors(nv)

	var loss, rtt, oneWay mean
	for _, p := range snap.Probes {
		if p.Kind != "link" {
			continue
		}
		loss.add(p.LossPct)
		if p.Received > 0 {
			rtt.add(p.LatencyMs)
		}
		if p.ForwardMs != nil {
			oneWay.add(*p.ForwardMs)
		}
	}
	nv.ProbeLoss, nv.ProbeLatency, nv.ProbeOneWay = loss.rounded(1), rtt.rounded(2), oneWay.rounded(2)

	var unsynced int
	if nv.Clock, unsynced = clockState(snap.Probes); unsynced > 0 {
		nv.Reasons = append(nv.Reasons, fmt.Sprintf("clock disagreement on %d probes: one-way delays hidden, round trip used", unsynced))
	}

	neighborScore := 40.0
	if nv.NeighborCount > 0 {
		neighborScore = 40 * float64(nv.NeighborsUp) / float64(nv.NeighborCount)
		if nv.NeighborsUp < nv.NeighborCount {
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("%d/%d neighbors up", nv.NeighborsUp, nv.NeighborCount))
		}
	}

	probeScore := 40.0
	if loss.n > 0 {
		avgLoss, avgRTT := orZero(nv.ProbeLoss), orZero(nv.ProbeLatency)
		probeScore = 40 * (1 - avgLoss/100)
		if avgLoss > cfg.DegradedLossPct {
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("link probe loss %.1f%%", avgLoss))
		}
		if avgRTT > cfg.DegradedLatencyMs {
			probeScore *= 0.75
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("link probe RTT %.1f ms", avgRTT))
		}
	}

	daemonScore := 20.0
	if !set(snap.Daemons)["zebra"] {
		daemonScore = 0
		nv.Reasons = append(nv.Reasons, "zebra not running")
	}
	for _, b := range snap.BFDPeers {
		if b.Status != "up" {
			nv.Reasons = append(nv.Reasons, fmt.Sprintf("BFD %s on %s %s", b.Peer, b.Interface, b.Status))
		}
	}
	if len(snap.Errors) > 0 {
		daemonScore = math.Max(daemonScore-10, 0)
		nv.Reasons = append(nv.Reasons, fmt.Sprintf("%d collector errors", len(snap.Errors)))
	}

	nv.Health = math.Round(neighborScore + probeScore + daemonScore)
	switch {
	case nv.Health >= 80:
		nv.Status = StatusHealthy
	case nv.Health >= 50:
		nv.Status = StatusDegraded
	default:
		nv.Status = StatusDown
	}
}
