package collector

import (
	"context"
	"strconv"
	"strings"

	"frr-control-plane/internal/model"
)

type slowData struct {
	ospfCosts     map[string]int
	ospfRouters   []model.OSPFRouterLSA
	ospfNetworks  []model.OSPFNetworkLSA
	ospfLSAs      int
	ospf6Prefixes []model.OSPF6Prefix
	bgpRoutes     []model.BGPRoute
	isisRouters   []model.ISISRouter
	tables        []model.Table
	bgpIdentity   map[string]BGPNeighborInfo
	routerID      string
	errors        []string
}

func (c *Collector) collectSlow(ctx context.Context, running map[string]bool) slowData {
	cmds := &commands{ctx: ctx, runner: c.Runner}
	var sl slowData
	if running["ospfd"] {
		sl.ospfCosts = fetch(cmds, "show ip ospf interface json", ParseOSPFInterfaceCosts)
		sl.ospfRouters = fetch(cmds, "show ip ospf database router json", ParseOSPFRouterLSAs)
		sl.ospfNetworks = fetch(cmds, "show ip ospf database network json", ParseOSPFNetworkLSAs)
		sl.ospfLSAs = fetch(cmds, "show ip ospf database json", CountOSPFLSAs)
		sl.routerID = routerIDFrom(cmds.raw("show ip ospf json"))
	}
	if running["ospf6d"] {
		sl.ospf6Prefixes = fetch(cmds, "show ipv6 ospf6 database intra-prefix json", ParseOSPF6Prefixes)
	}
	if running["isisd"] {
		sl.isisRouters = c.isisRouters(cmds)
	}
	if running["bgpd"] {
		ipv4 := cmds.raw("show ip bgp json")
		sl.bgpRoutes = append(parse(cmds, ipv4, ParseBGPRoutes), fetch(cmds, "show bgp ipv6 unicast json", ParseBGPRoutes)...)
		sl.bgpIdentity = fetch(cmds, "show bgp neighbors json", ParseBGPNeighbors)
		if sl.routerID == "" {
			sl.routerID = routerIDFrom(ipv4)
		}
	}
	sl.tables = collectTables(ctx, c.Runner, running, false)
	sl.errors = cmds.errors
	return sl
}

// isisRouters names each LSP's neighbors by hostname so links can be matched to routers.
func (c *Collector) isisRouters(cmds *commands) []model.ISISRouter {
	routers := fetch(cmds, "show isis database detail json", ParseISISDatabase)
	hostnames := ParseISISHostnames(cmds.raw("show isis hostname"))
	for i := range routers {
		for j, id := range routers[i].Neighbors {
			if name := hostnames[id]; name != "" {
				routers[i].Neighbors[j] = name
			}
		}
	}
	return routers
}

func adjacencyKey(s *model.Snapshot) string {
	var b strings.Builder
	b.WriteString(strings.Join(s.Daemons, ","))
	for _, n := range s.OSPFNeighbors {
		b.WriteString("|" + n.RouterID + "=" + n.State)
	}
	for _, n := range s.OSPF6Neighbors {
		b.WriteString("|6" + n.RouterID + "=" + n.State)
	}
	for _, n := range s.ISISNeighbors {
		b.WriteString("|isis" + n.System + "=" + n.State)
	}
	for _, p := range s.BGPPeers {
		b.WriteString("|" + p.Address + "=" + p.State)
	}
	for _, i := range s.Interfaces {
		b.WriteString("|" + i.Name + "=" + strconv.FormatBool(i.Up))
	}
	return b.String()
}

func routerIDFrom(data []byte) string {
	compact := strings.ReplaceAll(string(data), `": "`, `":"`)
	_, rest, ok := strings.Cut(compact, `"routerId":"`)
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, `"`)
	return id
}
