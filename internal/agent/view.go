package agent

import (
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
