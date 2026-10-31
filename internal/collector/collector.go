package collector

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"frr-metrics/internal/model"
)

// Collector builds snapshots of the local FRR instance.
type Collector struct {
	Node     string
	Runner   Runner
	Position *model.Position
	Interval time.Duration
	Prober   Prober
	// SysfsRoot, when set (normally "/sys/class/net"), supplies interface
	// counters if zebra's JSON lacks them.
	SysfsRoot string
	// SlowEvery refreshes slow-changing data (OSPF database and interface
	// costs, BGP table and neighbor identities) only every SlowEvery polls,
	// or right away when adjacencies change. 0 or 1 refreshes every poll.
	SlowEvery int

	polls   int
	slow    slowData
	slowKey string // daemons + adjacency fingerprint at the last slow refresh
}

// slowData is the cached result of the slow collectors.
type slowData struct {
	ospfCosts    map[string]int
	ospfRouters  []model.OSPFRouterLSA
	ospfNetworks []model.OSPFNetworkLSA
	ospfLSAs     int
	routerID     string
	bgpRoutes    []model.BGPRoute
	bgpIdentity  map[string]BGPNeighborInfo
	errors       []string
}

// Collect gathers one snapshot. remote lists other routers' addresses for
// end-to-end probes; link probes target directly connected neighbors.
func (c *Collector) Collect(ctx context.Context, remote []model.ProbeTarget) model.Snapshot {
	s := model.Snapshot{Node: c.Node, Timestamp: time.Now().UTC(), Position: c.Position,
		IntervalSec: c.Interval.Seconds()}
	fail := func(err error) { s.Errors = append(s.Errors, err.Error()) }
	run := func(cmd string) []byte {
		out, err := c.Runner.Run(ctx, cmd)
		if err != nil {
			fail(err)
			return nil
		}
		return out
	}

	daemons, err := DetectDaemons(ctx, c.Runner)
	if err != nil {
		fail(err)
	}
	s.Daemons = daemons
	has := map[string]bool{}
	for _, d := range daemons {
		has[d] = true
	}

	// Fast, protocol-independent collectors (zebra).
	if out := run("show interface json"); out != nil {
		if ifs, err := ParseInterfaces(out); err != nil {
			fail(err)
		} else {
			s.Interfaces = ifs
		}
	}
	for _, cmd := range []string{"show ip route json", "show ipv6 route json"} {
		if out := run(cmd); out != nil {
			if rs, err := ParseRoutes(out); err != nil {
				fail(err)
			} else {
				s.Routes = append(s.Routes, rs...)
			}
		}
	}
	if c.SysfsRoot != "" {
		c.fillSysfsCounters(s.Interfaces)
	}

	// The running config is read every poll (it is cheap) so a change lands
	// in the same poll as the route changes it causes.
	if out := run("show running-config"); out != nil {
		s.Config = CleanConfig(string(out))
	}

	// Fast protocol collectors, only for daemons that are running.
	if has["ospfd"] {
		if out := run("show ip ospf neighbor json"); out != nil {
			if ns, err := ParseOSPFNeighbors(out); err != nil {
				fail(err)
			} else {
				s.OSPFNeighbors = ns
			}
		}
	}
	if has["ospf6d"] {
		if out := run("show ipv6 ospf6 neighbor json"); out != nil {
			if ns, err := ParseOSPF6Neighbors(out); err != nil {
				fail(err)
			} else {
				s.OSPF6Neighbors = ns
			}
		}
	}
	if has["bgpd"] {
		if out := run("show bgp summary json"); out != nil {
			if ps, err := ParseBGPSummary(out); err != nil {
				fail(err)
			} else {
				s.BGPPeers = ps
			}
		}
	}
	if has["bfdd"] {
		if out := run("show bfd peers json"); out != nil {
			if ps, err := ParseBFDPeers(out); err != nil {
				fail(err)
			} else {
				s.BFDPeers = ps
			}
		}
	}

	// Slow collectors: refreshed periodically, or when adjacencies change.
	key := adjacencyKey(&s)
	if c.polls%max(c.SlowEvery, 1) == 0 || key != c.slowKey {
		c.slow = c.collectSlow(ctx, has)
		c.slowKey = key
	}
	c.polls++
	sl := c.slow
	s.Errors = append(s.Errors, sl.errors...)
	for i := range s.Interfaces {
		s.Interfaces[i].OSPFCost = sl.ospfCosts[s.Interfaces[i].Name]
	}
	s.OSPFRouters, s.OSPFNetworks, s.OSPFLSACount, s.BGPRoutes = sl.ospfRouters, sl.ospfNetworks, sl.ospfLSAs, sl.bgpRoutes
	for i := range s.BGPPeers {
		n := sl.bgpIdentity[s.BGPPeers[i].Address]
		s.BGPPeers[i].RouterID, s.BGPPeers[i].Hostname = n.RouterID, n.Hostname
	}
	s.RouterID = sl.routerID
	if s.RouterID == "" {
		s.RouterID = loopbackAddress(s.Interfaces, false)
	}

	// Active measurements.
	targets := map[string]string{}
	linkSrc := map[string]string{}
	for _, a := range linkNeighborAddresses(s) {
		targets[a] = "link"
		if local := localAddrFor(s.Interfaces, a); local != "" {
			linkSrc[a] = local
		}
	}
	for _, t := range remote {
		if t.Node != c.Node && t.Address != "" {
			if _, isLink := targets[t.Address]; !isLink {
				targets[t.Address] = "e2e"
			}
		}
	}
	p := c.Prober
	if p.SourceIP == "" {
		p.SourceIP = s.RouterID
	}
	if p.SourceIP6 == "" {
		p.SourceIP6 = loopbackAddress(s.Interfaces, true)
	}
	p.LinkSources = linkSrc
	s.Probes = p.ProbeAll(ctx, targets)
	return s
}

func (c *Collector) collectSlow(ctx context.Context, has map[string]bool) slowData {
	var sl slowData
	run := func(cmd string) []byte {
		out, err := c.Runner.Run(ctx, cmd)
		if err != nil {
			sl.errors = append(sl.errors, err.Error())
			return nil
		}
		return out
	}
	keep := func(err error) {
		if err != nil {
			sl.errors = append(sl.errors, err.Error())
		}
	}
	if has["ospfd"] {
		if out := run("show ip ospf interface json"); out != nil {
			var err error
			sl.ospfCosts, err = ParseOSPFInterfaceCosts(out)
			keep(err)
		}
		if out := run("show ip ospf database router json"); out != nil {
			var err error
			sl.ospfRouters, err = ParseOSPFRouterLSAs(out)
			keep(err)
		}
		if out := run("show ip ospf database network json"); out != nil {
			var err error
			sl.ospfNetworks, err = ParseOSPFNetworkLSAs(out)
			keep(err)
		}
		if out := run("show ip ospf database json"); out != nil {
			sl.ospfLSAs, _ = CountOSPFLSAs(out)
		}
		if out := run("show ip ospf json"); out != nil {
			sl.routerID = routerIDFrom(out)
		}
	}
	if has["bgpd"] {
		if out := run("show ip bgp json"); out != nil {
			var err error
			sl.bgpRoutes, err = ParseBGPRoutes(out)
			keep(err)
			if sl.routerID == "" {
				sl.routerID = routerIDFrom(out)
			}
		}
		if out := run("show bgp neighbors json"); out != nil {
			var err error
			sl.bgpIdentity, err = ParseBGPNeighbors(out)
			keep(err)
		}
	}
	return sl
}

// adjacencyKey fingerprints the neighbor states so that a change forces a
// slow refresh (an adjacency change usually changes the OSPF database too).
func adjacencyKey(s *model.Snapshot) string {
	var b strings.Builder
	b.WriteString(strings.Join(s.Daemons, ","))
	for _, n := range s.OSPFNeighbors {
		b.WriteString("|" + n.RouterID + "=" + n.State)
	}
	for _, n := range s.OSPF6Neighbors {
		b.WriteString("|6" + n.RouterID + "=" + n.State)
	}
	for _, p := range s.BGPPeers {
		b.WriteString("|" + p.Address + "=" + p.State)
	}
	for _, i := range s.Interfaces {
		b.WriteString("|" + i.Name + "=" + strconv.FormatBool(i.Up))
	}
	return b.String()
}

// linkNeighborAddresses returns addresses of directly attached peers: OSPF
// neighbors, BGP peers and next hops of static routes (link-local excluded:
// they need a zone and OSPFv3 shares its links with OSPFv2 anyway).
func linkNeighborAddresses(s model.Snapshot) []string {
	set := map[string]bool{}
	for _, n := range s.OSPFNeighbors {
		set[n.Address] = true
	}
	for _, p := range s.BGPPeers {
		set[p.Address] = true
	}
	for _, r := range s.Routes {
		if r.Protocol == "static" {
			for _, nh := range r.NextHops {
				set[nh.IP] = true
			}
		}
	}
	delete(set, "")
	out := make([]string, 0, len(set))
	for a := range set {
		if ip, err := netip.ParseAddr(a); err == nil && !ip.IsLinkLocalUnicast() {
			out = append(out, a)
		}
	}
	return out
}

// loopbackAddress picks a global address on lo (IPv4 or IPv6) as a router ID
// or probe source.
func loopbackAddress(ifs []model.Interface, v6 bool) string {
	for _, i := range ifs {
		if i.Name != "lo" {
			continue
		}
		for _, a := range i.Addresses {
			p, err := netip.ParsePrefix(a)
			if err != nil || p.Addr().IsLoopback() || p.Addr().Is4() == v6 {
				continue
			}
			return p.Addr().String()
		}
	}
	return ""
}

// routerIDFrom pulls a top-level "routerId" field out of any FRR JSON blob.
func routerIDFrom(data []byte) string {
	s := strings.ReplaceAll(string(data), `": "`, `":"`)
	_, rest, ok := strings.Cut(s, `"routerId":"`)
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, `"`)
	return id
}

func (c *Collector) fillSysfsCounters(ifs []model.Interface) {
	read := func(dev, name string) uint64 {
		b, err := os.ReadFile(filepath.Join(c.SysfsRoot, dev, "statistics", name))
		if err != nil {
			return 0
		}
		v, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		return v
	}
	for i := range ifs {
		f := &ifs[i]
		if f.RxBytes != 0 || f.TxBytes != 0 {
			continue
		}
		f.RxBytes, f.TxBytes = read(f.Name, "rx_bytes"), read(f.Name, "tx_bytes")
		f.RxPackets, f.TxPackets = read(f.Name, "rx_packets"), read(f.Name, "tx_packets")
		f.RxErrors, f.TxErrors = read(f.Name, "rx_errors"), read(f.Name, "tx_errors")
	}
}

// localAddrFor returns this node's address on the subnet containing peer.
func localAddrFor(ifs []model.Interface, peer string) string {
	ip, err := netip.ParseAddr(peer)
	if err != nil {
		return ""
	}
	for _, i := range ifs {
		for _, a := range i.Addresses {
			if p, err := netip.ParsePrefix(a); err == nil && p.Bits() < p.Addr().BitLen() && p.Contains(ip) {
				return p.Addr().String()
			}
		}
	}
	return ""
}
