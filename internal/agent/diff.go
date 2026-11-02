package agent

import (
	"fmt"
	"sort"
	"strings"

	"frr-control-plane/internal/model"
)

type session struct {
	key, label, state string
	up                bool
}

func neighborSessions(snap *model.Snapshot) []session {
	var out []session
	for _, n := range snap.OSPFNeighbors {
		out = append(out, session{"ospf/" + n.RouterID, "OSPF neighbor " + n.RouterID, n.State, n.Full()})
	}
	for _, n := range snap.OSPF6Neighbors {
		out = append(out, session{"ospf6/" + n.RouterID, "OSPFv3 neighbor " + n.RouterID, n.State, n.Full()})
	}
	for _, n := range snap.ISISNeighbors {
		out = append(out, session{"isis/" + n.System, "IS-IS neighbor " + n.System, n.State, n.Up()})
	}
	for _, s := range tableSessions(snap) {
		state := s.State
		if state == "" {
			state = "present"
		}
		out = append(out, session{strings.ToLower(s.Protocol) + "/" + s.Key, s.Protocol + " " + s.Key, state, s.Up})
	}
	for _, p := range snap.BGPPeers {
		out = append(out, session{"bgp/" + p.Address, "BGP peer " + p.Address, p.State, p.Established()})
	}
	return out
}

func (s *Store) diffNeighbors(old, cur *model.Snapshot) {
	was := map[string]session{}
	for _, x := range neighborSessions(old) {
		was[x.key] = x
	}
	for _, x := range neighborSessions(cur) {
		prev, known := was[x.key]
		delete(was, x.key)
		switch {
		case !known:
			s.event(s.self, "node", "neighbor-change", sev(x.up), fmt.Sprintf("%s appeared (%s)", x.label, x.state))
		case prev.state != x.state:
			s.event(s.self, "node", "neighbor-change", sev(x.up), fmt.Sprintf("%s: %s -> %s", x.label, prev.state, x.state))
		}
	}
	for _, x := range was {
		s.event(s.self, "node", "neighbor-change", "error", fmt.Sprintf("%s lost (was %s)", x.label, x.state))
	}
}

const bgpPrefixDropMinimum = 5

func (s *Store) diffBGPPrefixes(old, cur *model.Snapshot) {
	before := map[string]int{}
	for _, p := range old.BGPPeers {
		before[p.Address] = p.PrefixesReceived
	}
	for _, p := range cur.BGPPeers {
		was := before[p.Address]
		if !p.Established() || was < bgpPrefixDropMinimum {
			continue
		}
		if drop := 100 * float64(was-p.PrefixesReceived) / float64(was); drop >= s.cfg.BGPPrefixDropPct {
			s.event(s.self, "node", "bgp-prefix-drop", "warning",
				fmt.Sprintf("BGP peer %s: prefixes received fell from %d to %d (-%.0f%%)", p.Address, was, p.PrefixesReceived, drop))
		}
	}
}

func (s *Store) diffDaemons(old, cur *model.Snapshot) {
	was, now := set(old.Daemons), set(cur.Daemons)
	for d := range now {
		if !was[d] {
			s.event(s.self, "node", "daemon-change", "info", d+" started")
		}
	}
	for d := range was {
		if !now[d] {
			s.event(s.self, "node", "daemon-change", "error", d+" stopped")
		}
	}
}

func (s *Store) diffInterfaces(old, cur *model.Snapshot) {
	was := map[string]bool{}
	for _, i := range old.Interfaces {
		was[i.Name] = i.Up
	}
	for _, i := range cur.Interfaces {
		up, known := was[i.Name]
		delete(was, i.Name)
		switch {
		case !known:
			s.event(s.self, "node", "interface-change", "info", fmt.Sprintf("interface %s appeared (%s)", i.Name, updown(i.Up)))
		case up != i.Up:
			s.event(s.self, "node", "interface-change", sev(i.Up), fmt.Sprintf("interface %s went %s", i.Name, updown(i.Up)))
		}
	}
	for name := range was {
		s.event(s.self, "node", "interface-change", "warning", "interface "+name+" removed")
	}
}

func (s *Store) diffBFD(old, cur *model.Snapshot) {
	key := func(b model.BFDPeer) string { return b.Peer + "%" + b.Interface }
	was := map[string]string{}
	for _, b := range old.BFDPeers {
		was[key(b)] = b.Status
	}
	for _, b := range cur.BFDPeers {
		prev, known := was[key(b)]
		if !known || prev == b.Status {
			continue
		}
		severity := "info"
		if b.Status == "down" {
			severity = "error"
		}
		s.event(s.self, "node", "bfd-change", severity, fmt.Sprintf("BFD %s (%s): %s -> %s", b.Peer, b.Interface, prev, b.Status))
	}
}

func routeKey(r model.Route) string {
	var next []string
	for _, nh := range hops(r) {
		next = append(next, nh.IP+" "+nh.Interface)
	}
	if len(next) == 0 {
		return r.Protocol + " via - " + r.Interface
	}
	sort.Strings(next)
	return r.Protocol + " via " + strings.Join(next, " + ")
}

func (s *Store) diffRoutes(old, cur *model.Snapshot) bool {
	was := map[string]string{}
	for _, r := range old.Routes {
		if r.Selected {
			was[r.Prefix] = routeKey(r)
		}
	}
	changed := false
	for _, r := range cur.Routes {
		if !r.Selected {
			continue
		}
		key := routeKey(r)
		prev, known := was[r.Prefix]
		delete(was, r.Prefix)
		switch {
		case !known:
			s.event(s.self, "node", "route-added", "info", fmt.Sprintf("%s (%s)", r.Prefix, key))
		case prev != key:
			s.event(s.self, "node", "route-changed", "warning", fmt.Sprintf("%s: %s -> %s", r.Prefix, prev, key))
		default:
			continue
		}
		changed = true
	}
	for prefix, key := range was {
		s.event(s.self, "node", "route-removed", "warning", fmt.Sprintf("%s (was %s)", prefix, key))
		changed = true
	}
	return changed
}

func (s *Store) diffSnapshots(old, cur *model.Snapshot) {
	s.diffDaemons(old, cur)
	s.diffInterfaces(old, cur)
	s.diffNeighbors(old, cur)
	s.diffBGPPrefixes(old, cur)
	s.diffBFD(old, cur)
	if len(old.OSPFRouters) != len(cur.OSPFRouters) {
		s.event(s.self, "node", "lsdb-change", "info", fmt.Sprintf("OSPF database now has %d routers (was %d)", len(cur.OSPFRouters), len(old.OSPFRouters)))
	}
	if s.diffRoutes(old, cur) && !s.kernelTimed {
		s.routeChanged(s.now())
	}
}

func tableSessions(snap *model.Snapshot) []model.Session {
	var out []model.Session
	for _, t := range snap.Tables {
		out = append(out, t.Sessions()...)
	}
	return out
}
