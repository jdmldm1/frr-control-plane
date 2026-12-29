package collector

import (
	"bytes"
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"frr-control-plane/internal/model"
)

type Collector struct {
	Node      string
	Runner    Runner
	Interval  time.Duration
	Prober    Prober
	SysfsRoot string
	SlowEvery int

	polls   int
	routes  routeCache
	slow    slowData
	slowKey string
}

type commands struct {
	ctx    context.Context
	runner Runner
	errors []string
}

func (c *commands) fail(err error) { c.errors = append(c.errors, err.Error()) }

func (c *commands) raw(cmd string) []byte {
	out, err := c.runner.Run(c.ctx, cmd)
	if err != nil {
		c.fail(err)
		return nil
	}
	return out
}

func parse[T any](c *commands, out []byte, f func([]byte) (T, error)) (v T) {
	if len(bytes.TrimSpace(out)) == 0 {
		return
	}
	v, err := f(out)
	if err != nil {
		c.fail(err)
	}
	return
}

func fetch[T any](c *commands, cmd string, f func([]byte) (T, error)) T {
	return parse(c, c.raw(cmd), f)
}

func (c *Collector) Collect(ctx context.Context, remote []model.ProbeTarget) model.Snapshot {
	cmds := &commands{ctx: ctx, runner: c.Runner}
	s := model.Snapshot{Node: c.Node, Timestamp: time.Now().UTC(), IntervalSec: c.Interval.Seconds()}

	daemons, err := DetectDaemons(ctx, c.Runner)
	if err != nil {
		cmds.fail(err)
	}
	s.Daemons = daemons
	running := map[string]bool{}
	for _, d := range daemons {
		running[d] = true
	}

	s.Interfaces = fetch(cmds, "show interface json", ParseInterfaces)
	s.Routes, s.VRFRoutes = c.currentRoutes(cmds)
	if out, err := c.Runner.Run(ctx, "show version"); err == nil {
		s.Version = ParseVersion(out)
	}
	if c.SysfsRoot != "" {
		c.fillSysfsCounters(s.Interfaces)
	}
	if out := cmds.raw("show running-config"); out != nil {
		s.Config = CleanConfig(string(out))
		s.Hostname = HostnameFrom(s.Config)
	}

	if running["ospfd"] {
		s.OSPFNeighbors = fetch(cmds, "show ip ospf neighbor json", ParseOSPFNeighbors)
	}
	if running["ospf6d"] {
		s.OSPF6Neighbors = fetch(cmds, "show ipv6 ospf6 neighbor json", ParseOSPF6Neighbors)
	}
	if running["bgpd"] {
		s.BGPPeers = fetch(cmds, "show bgp summary json", ParseBGPSummary)
	}
	if running["isisd"] {
		s.ISISNeighbors = fetch(cmds, "show isis neighbor detail json", ParseISISNeighbors)
	}
	if running["ripd"] {
		s.RIPSources = ParseRIPSources(cmds.raw("show ip rip status"))
	}
	if running["bfdd"] {
		s.BFDPeers = fetch(cmds, "show bfd peers json", ParseBFDPeers)
	}

	s.Tables = collectTables(ctx, c.Runner, running, true)
	c.refreshSlow(ctx, &s, running)
	c.applySlow(&s)
	s.Errors = append(cmds.errors, c.slow.errors...)
	s.Probes = c.probe(ctx, &s, remote)
	return s
}

const largeRouteTable = 20_000

type routeCache struct{ main, vrf []model.Route }

// A table this large takes seconds to fetch and parse, so it is refreshed on the slow cadence.
func (c *Collector) currentRoutes(cmds *commands) (main, vrf []model.Route) {
	large := len(c.routes.main)+len(c.routes.vrf) > largeRouteTable
	if large && c.polls%max(c.SlowEvery, 1) != 0 {
		return c.routes.main, c.routes.vrf
	}
	var routes []model.Route
	for _, family := range []string{"ip", "ipv6"} {
		routes = append(routes, c.familyRoutes(cmds, family)...)
	}
	c.routes.main, c.routes.vrf = SplitVRFs(routes)
	return c.routes.main, c.routes.vrf
}

func (c *Collector) familyRoutes(cmds *commands, family string) []model.Route {
	out, err := c.Runner.Run(cmds.ctx, "show "+family+" route vrf all json")
	if err != nil {
		out = cmds.raw("show " + family + " route json")
	}
	return parse(cmds, out, ParseRoutes)
}

func (c *Collector) refreshSlow(ctx context.Context, s *model.Snapshot, running map[string]bool) {
	key := adjacencyKey(s)
	if c.polls%max(c.SlowEvery, 1) == 0 || key != c.slowKey {
		c.slow = c.collectSlow(ctx, running)
		c.slowKey = key
	}
	c.polls++
}

func (c *Collector) applySlow(s *model.Snapshot) {
	sl := c.slow
	for i := range s.Interfaces {
		s.Interfaces[i].OSPFCost = sl.ospfCosts[s.Interfaces[i].Name]
	}
	for i := range s.BGPPeers {
		identity := sl.bgpIdentity[s.BGPPeers[i].Address]
		s.BGPPeers[i].RouterID, s.BGPPeers[i].Hostname = identity.RouterID, identity.Hostname
		if identity.RouterID != "" || identity.Hostname != "" {
			detail := identity.Detail
			s.BGPPeers[i].Detail = &detail
		}
	}
	s.OSPFRouters, s.OSPFNetworks, s.OSPFLSACount = sl.ospfRouters, sl.ospfNetworks, sl.ospfLSAs
	s.OSPF6Prefixes, s.BGPRoutes, s.ISISRouters = sl.ospf6Prefixes, sl.bgpRoutes, sl.isisRouters
	s.Tables = append(s.Tables, sl.tables...)
	s.RouterID = sl.routerID
	if s.RouterID == "" {
		s.RouterID = loopbackAddress(s.Interfaces, false)
	}
}

func (c *Collector) probe(ctx context.Context, s *model.Snapshot, remote []model.ProbeTarget) []model.Probe {
	targets := map[string]string{}
	p := c.Prober
	p.LinkSources = map[string]string{}
	for _, addr := range linkNeighborAddresses(s) {
		targets[addr] = "link"
		if local := localAddrFor(s.Interfaces, addr); local != "" {
			p.LinkSources[addr] = local
		}
	}
	for _, t := range remote {
		if _, isLink := targets[t.Address]; t.Node != c.Node && t.Address != "" && !isLink {
			targets[t.Address] = "e2e"
		}
	}
	if p.SourceIP == "" {
		p.SourceIP = s.RouterID
	}
	if p.SourceIP6 == "" {
		p.SourceIP6 = loopbackAddress(s.Interfaces, true)
	}
	return p.ProbeAll(ctx, targets)
}

func linkNeighborAddresses(s *model.Snapshot) []string {
	addrs := map[string]bool{}
	for _, n := range s.OSPFNeighbors {
		addrs[n.Address] = true
	}
	for _, p := range s.BGPPeers {
		addrs[p.Address] = true
	}
	for _, n := range s.ISISNeighbors {
		addrs[n.Address] = true
	}
	for _, r := range s.RIPSources {
		addrs[r.Address] = true
	}
	for _, r := range s.Routes {
		if r.Protocol != "static" {
			continue
		}
		for _, nh := range r.NextHops {
			addrs[nh.IP] = true
		}
	}
	var out []string
	for addr := range addrs {
		if ip, err := netip.ParseAddr(addr); err == nil && !ip.IsLinkLocalUnicast() {
			out = append(out, addr)
		}
	}
	return out
}

func loopbackAddress(ifs []model.Interface, v6 bool) string {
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

func (c *Collector) linkSpeed(dev string) int {
	b, err := os.ReadFile(filepath.Join(c.SysfsRoot, dev, "speed")) // #nosec G304 -- sysfs path for a local interface name
	if err != nil {
		return 0
	}
	mbps, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || mbps < 0 {
		return 0
	}
	return mbps
}

func (c *Collector) fillSysfsCounters(ifs []model.Interface) {
	read := func(dev, name string) uint64 {
		b, err := os.ReadFile(filepath.Join(c.SysfsRoot, dev, "statistics", name)) // #nosec G304 -- sysfs path for a local interface name
		if err != nil {
			return 0
		}
		v, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		return v
	}
	for i := range ifs {
		f := &ifs[i]
		f.SpeedMbps = c.linkSpeed(f.Name)
		if f.RxBytes != 0 || f.TxBytes != 0 {
			continue
		}
		f.RxBytes, f.TxBytes = read(f.Name, "rx_bytes"), read(f.Name, "tx_bytes")
		f.RxPackets, f.TxPackets = read(f.Name, "rx_packets"), read(f.Name, "tx_packets")
		f.RxErrors, f.TxErrors = read(f.Name, "rx_errors"), read(f.Name, "tx_errors")
	}
}
