package agent

import (
	"fmt"
	"math"
	"time"

	"frr-control-plane/internal/graph"
	"frr-control-plane/internal/model"
)

const defaultOSPFCost = 10

func (v *view) add(l LinkView) {
	if _, exists := v.links[l.ID]; !exists {
		v.links[l.ID] = l
	}
}

func (v *view) transitCost(rid, dr string) float64 {
	for _, lsa := range v.snap.OSPFRouters {
		if lsa.RouterID != rid {
			continue
		}
		for _, l := range lsa.Links {
			if l.Type == "transit" && l.ID == dr {
				return float64(l.Metric)
			}
		}
	}
	return defaultOSPFCost
}

func (v *view) lsdbLinks() {
	remote := func(a, b string, cost float64) {
		if a == b || a == v.selfRID || b == v.selfRID {
			return
		}
		src, dst := v.name(a), v.name(b)
		v.add(LinkView{ID: linkID(src, dst, "ospf"), Source: src, Target: dst, Protocol: "ospf", Seen: SeenLSDB,
			State: StateUp, Cost: cost})
	}
	for _, n := range v.snap.OSPFNetworks {
		for _, a := range n.Routers {
			for _, b := range n.Routers {
				remote(a, b, v.transitCost(a, n.DR))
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

func (v *view) isisLinks() {
	for _, r := range v.snap.ISISRouters {
		for i, name := range r.Neighbors {
			a, b := r.RouterID, v.isis[name]
			if a == "" || b == "" || a == b || a == v.selfRID || b == v.selfRID {
				continue
			}
			src, dst := v.name(a), v.name(b)
			v.add(LinkView{ID: linkID(src, dst, "isis"), Source: src, Target: dst, Protocol: "isis", Seen: SeenLSDB,
				State: StateUp, Cost: float64(r.Metrics[i])})
		}
	}
}

func (v *view) routeLinks() {
	others := graph.New()
	for _, l := range v.links {
		if l.State != StateDown && l.Source != v.s.self && l.Target != v.s.self {
			others.AddEdge(graph.Edge{From: l.Source, To: l.Target})
		}
	}
	for _, r := range v.snap.Routes {
		destination, ok := hostAddr(r.Prefix)
		if !ok || !r.Selected {
			continue
		}
		rid := destination
		if isV6(destination) {
			rid = v.addr[destination]
		}
		if v.routers[rid] == nil || rid == v.selfRID {
			continue
		}
		for _, nh := range hops(r) {
			via := v.addr[nh.IP]
			if via == "" || via == rid || via == v.selfRID {
				continue
			}
			src, dst := v.name(via), v.name(rid)
			if others.Reachable(src)[dst] {
				continue
			}
			v.add(LinkView{ID: linkID(src, dst, "route"), Source: src, Target: dst, Protocol: "route", Seen: SeenRoute,
				State: StateUp, Cost: math.Max(float64(r.Metric), 1), Note: fmt.Sprintf("%s route on %s", r.Protocol, v.s.self)})
		}
	}
}

func (s *Store) classify(up bool, reason string, rtt, oneWay, loss *float64) (string, string) {
	switch {
	case !up:
		return StateDown, reason
	case loss != nil && *loss >= s.cfg.DownLossPct:
		return StateDown, fmt.Sprintf("probe loss %.0f%%", *loss)
	case loss != nil && *loss > s.cfg.DegradedLossPct:
		return StateDegraded, fmt.Sprintf("probe loss %.0f%%", *loss)
	case oneWay != nil && 2**oneWay > s.cfg.DegradedLatencyMs:
		return StateDegraded, fmt.Sprintf("one-way latency %.1f ms", *oneWay)
	case oneWay == nil && rtt != nil && *rtt > s.cfg.DegradedLatencyMs:
		return StateDegraded, fmt.Sprintf("latency %.1f ms", *rtt)
	}
	return StateUp, ""
}

var linkSeverity = map[string]string{StateUp: "info", StateDegraded: "warning", StateDown: "error"}

func (s *Store) transition(ls *linkState, l *LinkView, now time.Time) {
	was := ls.view.State
	if was == l.State {
		return
	}
	l.LastChange = now
	if was != StateDown && l.State == StateDown {
		l.Flaps++
	}
	detail := fmt.Sprintf("%s -> %s", was, l.State)
	if l.Reason != "" {
		detail += " (" + l.Reason + ")"
	}
	s.event(l.ID, "link", "link-state", linkSeverity[l.State], detail)
	if was == StateDown || l.State == StateDown {
		s.conv.open(now)
	}
}

func bfdInfo(b model.BFDPeer) *BFDInfo {
	return &BFDInfo{Status: b.Status, DetectMs: b.DetectMs(), TxMs: b.TxMs, RxMs: b.RxMs, Multiplier: b.Multiplier, UptimeSec: b.UptimeSec}
}
