package agent

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"frr-control-plane/internal/model"
)

type HopView struct {
	IP        string `json:"ip,omitempty"`
	Interface string `json:"interface,omitempty"`
	Active    bool   `json:"active"`
	Via       string `json:"via,omitempty"`
}

type RouteCandidate struct {
	Protocol string    `json:"protocol"`
	Distance int       `json:"distance"`
	Metric   int       `json:"metric"`
	Selected bool      `json:"selected"`
	NextHops []HopView `json:"nextHops"`
	Verdict  string    `json:"verdict"`
}

type RouteLookup struct {
	Query      string           `json:"query"`
	VRF        string           `json:"vrf,omitempty"`
	Prefix     string           `json:"prefix"`
	Candidates []RouteCandidate `json:"candidates"`
}

type RouteSummary struct {
	Prefix     string `json:"prefix"`
	Protocol   string `json:"protocol"`
	NextHops   int    `json:"nextHops"`
	Candidates int    `json:"candidates"`
}

func verdict(c, winner model.Route, alone bool) string {
	switch {
	case c.Selected && alone:
		return "only route"
	case c.Selected:
		return fmt.Sprintf("best: lowest distance (%d)", c.Distance)
	case winner.Prefix == "":
		return "not installed"
	case c.Distance > winner.Distance:
		return fmt.Sprintf("loses: distance %d > %d", c.Distance, winner.Distance)
	case c.Distance == winner.Distance && c.Metric > winner.Metric:
		return fmt.Sprintf("loses: metric %d > %d", c.Metric, winner.Metric)
	}
	return "not installed (next hop unusable)"
}

func (s *Store) hopViews(r model.Route) []HopView {
	out := []HopView{}
	for _, nh := range r.NextHops {
		out = append(out, HopView{IP: nh.IP, Interface: nh.Interface, Active: nh.Active, Via: s.addrNames[nh.IP]})
	}
	return out
}

func entriesFor(routes []model.Route, prefix string) (entries []model.Route, winner model.Route) {
	for _, r := range routes {
		if r.Prefix != prefix {
			continue
		}
		entries = append(entries, r)
		if r.Selected {
			winner = r
		}
	}
	sort.SliceStable(entries, func(a, b int) bool {
		if entries[a].Selected != entries[b].Selected {
			return entries[a].Selected
		}
		return entries[a].Distance < entries[b].Distance
	})
	return
}

func matchPrefix(routes []model.Route, query string) string {
	query = strings.TrimSpace(query)
	if p, err := netip.ParsePrefix(query); err == nil {
		return p.Masked().String()
	}
	if best := bestRoute(routes, query); best != nil {
		return best.Prefix
	}
	return ""
}

func (s *Store) routesIn(vrf string) []model.Route {
	if vrf == "" || vrf == "default" {
		return s.snap.Routes
	}
	var out []model.Route
	for _, r := range s.snap.VRFRoutes {
		if r.VRF == vrf {
			out = append(out, r)
		}
	}
	return out
}

func (s *Store) VRFs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{"default"}
	if s.snap == nil {
		return out
	}
	seen := map[string]bool{}
	for _, r := range s.snap.VRFRoutes {
		if !seen[r.VRF] {
			seen[r.VRF] = true
			out = append(out, r.VRF)
		}
	}
	sort.Strings(out[1:])
	return out
}

func (s *Store) RouteLookup(query, vrf string) (RouteLookup, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap == nil {
		return RouteLookup{}, false
	}
	routes := s.routesIn(vrf)
	prefix := matchPrefix(routes, query)
	entries, winner := entriesFor(routes, prefix)
	if len(entries) == 0 {
		return RouteLookup{}, false
	}
	lookup := RouteLookup{Query: query, Prefix: prefix, VRF: vrf}
	for _, r := range entries {
		lookup.Candidates = append(lookup.Candidates, RouteCandidate{Protocol: r.Protocol, Distance: r.Distance, Metric: r.Metric,
			Selected: r.Selected, NextHops: s.hopViews(r), Verdict: verdict(r, winner, len(entries) == 1)})
	}
	return lookup, true
}

func (s *Store) RoutePrefixes(vrf string) []RouteSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []RouteSummary{}
	if s.snap == nil {
		return out
	}
	routes := s.routesIn(vrf)
	count := map[string]int{}
	for _, r := range routes {
		count[r.Prefix]++
	}
	for _, r := range routes {
		if r.Selected {
			out = append(out, RouteSummary{Prefix: r.Prefix, Protocol: r.Protocol, NextHops: len(hops(r)), Candidates: count[r.Prefix]})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Prefix < out[b].Prefix })
	return out
}

func (s *Store) Protocols() []model.Table {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap == nil || s.snap.Tables == nil {
		return []model.Table{}
	}
	return s.snap.Tables
}
