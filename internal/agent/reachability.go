package agent

import (
	"frr-control-plane/internal/model"
)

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
		if n.Loopback6 != "" {
			if p, ok := probes[n.Loopback6]; ok {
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
