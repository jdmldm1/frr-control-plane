package agent

import (
	"fmt"
	"net/netip"
	"strings"

	"frr-control-plane/internal/model"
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

type view struct {
	s       *Store
	snap    *model.Snapshot
	selfRID string
	lo6     map[string]string
	routers map[string]*router
	addr    map[string]string
	isis    map[string]string
	probes  map[string]model.Probe
	bfd     map[string]model.BFDPeer
	links   map[string]LinkView
}

func newView(s *Store) *view {
	v := &view{s: s, snap: s.snap, selfRID: s.snap.RouterID, lo6: map[string]string{}, routers: map[string]*router{},
		addr: map[string]string{}, isis: map[string]string{}, probes: map[string]model.Probe{}, bfd: map[string]model.BFDPeer{}, links: map[string]LinkView{}}
	if v.selfRID == "" {
		v.selfRID = "self"
	}
	for _, p := range s.snap.Probes {
		v.probes[p.Address] = p
	}
	for _, b := range s.snap.BFDPeers {
		if !strings.HasPrefix(b.Peer, "fe80") {
			v.bfd[b.Peer] = b
		}
	}
	return v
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

func (v *view) name(rid string) string {
	if rid == v.selfRID {
		return v.s.self
	}
	if r, ok := v.routers[rid]; ok && r.hostname != "" {
		return r.hostname
	}
	return rid
}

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
		if err == nil && p.Bits() > 0 && p.Bits() > bestBits && p.Contains(ip) {
			best, bestBits = &routes[i], p.Bits()
		}
	}
	return best
}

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

func loopbackOf(ifs []model.Interface, v6 bool) string {
	for _, i := range ifs {
		if i.Name != "lo" {
			continue
		}
		for _, a := range i.Addresses {
			if p, err := netip.ParsePrefix(a); err == nil && !p.Addr().IsLoopback() && p.Addr().Is4() != v6 {
				return p.Addr().String()
			}
		}
	}
	return ""
}

func (v *view) discover() {
	v.discoverSelf()
	v.discoverOSPF()
	v.discoverBGP()
	v.discoverOSPF6()
	v.discoverISIS()
	v.discoverRIP()
	v.discoverTableSessions()
	v.discoverBGPLoopbacks()
	v.discoverStatic()
	v.discoverHostRoutes()
	v.discoverRemembered()
	v.markRouted()
}

func (v *view) discoverSelf() {
	v.router(v.selfRID, "self", "")
	for _, i := range v.snap.Interfaces {
		for _, a := range i.Addresses {
			if p, err := netip.ParsePrefix(a); err == nil {
				v.addr[p.Addr().String()] = v.selfRID
			}
		}
	}
}

func (v *view) discoverOSPF() {
	for _, lsa := range v.snap.OSPFRouters {
		v.router(lsa.RouterID, "ospf", "")
		for _, l := range lsa.Links {
			if l.Type == "transit" || l.Type == "p2p" {
				v.addr[l.Data] = lsa.RouterID
			}
		}
	}
	for _, n := range v.snap.OSPFNeighbors {
		v.router(n.RouterID, "ospf", "")
		v.addr[n.Address] = n.RouterID
	}
}

func (v *view) discoverISIS() {
	for _, r := range v.snap.ISISRouters {
		if r.RouterID == "" {
			continue
		}
		v.isis[r.Hostname] = r.RouterID
		v.router(r.RouterID, "isis", r.Hostname)
	}
	for _, n := range v.snap.ISISNeighbors {
		if rid := v.isis[n.System]; rid != "" && n.Address != "" {
			v.addr[n.Address] = rid
		}
	}
}

func (v *view) discoverRIP() {
	for _, s := range v.snap.RIPSources {
		if v.addr[s.Address] == "" {
			v.addr[s.Address] = s.Address
		}
		v.router(v.addr[s.Address], "rip", "")
	}
}

func (v *view) discoverTableSessions() {
	for _, s := range tableSessions(v.snap) {
		if s.Peer == "" {
			continue
		}
		rid := s.RouterID
		if rid == "" || rid == "0.0.0.0" {
			rid = v.addr[s.Peer]
		}
		if rid == "" {
			rid = s.Peer
		}
		v.addr[s.Peer] = rid
		v.router(rid, strings.ToLower(s.Protocol), "")
	}
}

func (v *view) discoverBGP() {
	for _, p := range v.snap.BGPPeers {
		if p.RouterID != "" {
			v.router(p.RouterID, "bgp", p.Hostname)
			v.addr[p.Address] = p.RouterID
		}
	}
}

func (v *view) setLoopback6(rid, addr string) {
	if _, taken := v.lo6[rid]; !taken {
		v.lo6[rid] = addr
	}
}

func (v *view) discoverOSPF6() {
	for _, n := range v.snap.OSPF6Neighbors {
		v.router(n.RouterID, "ospf6", "")
	}
	for _, p := range v.snap.OSPF6Prefixes {
		if a, ok := hostAddr(p.Prefix); ok && isV6(a) {
			v.router(p.Router, "ospf6", "")
			v.setLoopback6(p.Router, a)
			v.addr[a] = p.Router
		}
	}
}

func (v *view) discoverBGPLoopbacks() {
	peerByAS := map[string]string{}
	for _, p := range v.snap.BGPPeers {
		if p.RouterID != "" {
			peerByAS[fmt.Sprint(p.RemoteAS)] = p.RouterID
		}
	}
	for _, r := range v.snap.BGPRoutes {
		a, ok := hostAddr(r.Prefix)
		rid := peerByAS[strings.TrimSpace(r.ASPath)]
		if !ok || rid == "" {
			continue
		}
		v.addr[a] = rid
		if isV6(a) {
			v.setLoopback6(rid, a)
		}
	}
}

func (v *view) discoverStatic() {
	for _, r := range v.snap.Routes {
		if r.Protocol != "static" {
			continue
		}
		destination, ok := hostAddr(r.Prefix)
		if !ok {
			continue
		}
		rid := destination
		if isV6(destination) {
			if rid = v.addr[destination]; rid == "" {
				continue
			}
		}
		for _, nh := range r.NextHops {
			if nh.IP == "" || ifaceFor(v.snap, nh.IP) == nil {
				continue
			}
			if _, known := v.addr[nh.IP]; !known {
				v.addr[nh.IP] = rid
			}
			v.router(rid, "static", "")
		}
	}
}

func (v *view) discoverHostRoutes() {
	for _, r := range v.snap.Routes {
		switch r.Protocol {
		case "connected", "local", "kernel":
			continue
		}
		if a, ok := hostAddr(r.Prefix); ok && r.Selected && !isV6(a) && v.addr[a] == "" {
			v.router(a, "host route", "")
		}
	}
}

func (v *view) discoverRemembered() {
	for rid, k := range v.s.known {
		_, present := v.routers[rid]
		if !present && rid != v.selfRID && v.s.now().Sub(k.lastSeen) < v.s.cfg.ForgetAfter {
			v.router(rid, "remembered", k.hostname)
		}
	}
}

func (v *view) markRouted() {
	for rid, r := range v.routers {
		if rid != v.selfRID && bestRoute(v.snap.Routes, rid) != nil {
			r.sources["route"] = true
		}
	}
}
