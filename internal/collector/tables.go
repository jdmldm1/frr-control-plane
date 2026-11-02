package collector

import (
	"context"
	"encoding/json"
	"strings"

	"frr-control-plane/internal/model"
)

type tableSource struct {
	daemon, protocol, title, command, selectKey, skipPrefix string
	session                                                 *model.SessionShape
}

var tableSources = []tableSource{
	{daemon: "ldpd", protocol: "LDP", title: "Neighbors", command: "show mpls ldp neighbor json",
		session: &model.SessionShape{State: "state", Up: []string{"OPERATIONAL"}, Peer: "transportAddress", RouterID: "neighborId"}},
	{daemon: "ldpd", protocol: "LDP", title: "Label bindings", command: "show mpls ldp binding json"},
	{daemon: "ldpd", protocol: "LDP", title: "Discovery", command: "show mpls ldp discovery json"},
	{daemon: "ldpd", protocol: "LDP", title: "Interfaces", command: "show mpls ldp interface json"},
	{daemon: "zebra", protocol: "MPLS", title: "Label table", command: "show mpls table json"},

	{daemon: "pimd", protocol: "PIM", title: "Neighbors", command: "show ip pim neighbor json",
		session: &model.SessionShape{Peer: "neighbor"}},
	{daemon: "pimd", protocol: "PIM", title: "Interfaces", command: "show ip pim interface json"},
	{daemon: "pimd", protocol: "PIM", title: "Rendezvous points", command: "show ip pim rp-info json"},
	{daemon: "pimd", protocol: "PIM", title: "Upstream", command: "show ip pim upstream json"},
	{daemon: "pimd", protocol: "Multicast", title: "Routes", command: "show ip mroute json"},
	{daemon: "pimd", protocol: "Multicast", title: "IGMP groups", command: "show ip igmp groups json"},

	{daemon: "vrrpd", protocol: "VRRP", title: "Groups", command: "show vrrp json",
		session: &model.SessionShape{State: "v4.status", Up: []string{"Master", "Backup"}}},

	{daemon: "bgpd", protocol: "BGP", title: "Peers in other VRFs", command: "show bgp vrf all summary json", skipPrefix: "default /",
		session: &model.SessionShape{State: "state", Up: []string{"Established"}}},
	{daemon: "bgpd", protocol: "EVPN", title: "BGP EVPN peers", command: "show bgp l2vpn evpn summary json", selectKey: "peers"},
	{daemon: "zebra", protocol: "EVPN", title: "VNIs", command: "show evpn vni json"},
	{daemon: "zebra", protocol: "EVPN", title: "MAC addresses", command: "show evpn mac vni all json"},
	{daemon: "zebra", protocol: "EVPN", title: "ARP cache", command: "show evpn arp-cache vni all json"},

	{daemon: "ospfd", protocol: "OSPF", title: "Neighbors in other VRFs", command: "show ip ospf vrf all neighbor json", skipPrefix: "default /",
		session: &model.SessionShape{State: "nbrState", Up: []string{"Full*"}}},
	{daemon: "ospfd", protocol: "OSPF", title: "Areas", command: "show ip ospf json", selectKey: "areas"},
	{daemon: "ospfd", protocol: "OSPF", title: "Border routers", command: "show ip ospf border-routers json"},
	{daemon: "isisd", protocol: "IS-IS", title: "Summary", command: "show isis summary json"},
	{daemon: "fabricd", protocol: "OpenFabric", title: "Neighbors", command: "show openfabric neighbor json"},

	{daemon: "eigrpd", protocol: "EIGRP", title: "Neighbors", command: "show ip eigrp neighbors"},
	{daemon: "eigrpd", protocol: "EIGRP", title: "Topology", command: "show ip eigrp topology"},
	{daemon: "babeld", protocol: "Babel", title: "Interfaces", command: "show babel interface"},
	{daemon: "babeld", protocol: "Babel", title: "Neighbors", command: "show babel neighbor"},
	{daemon: "babeld", protocol: "Babel", title: "Routes", command: "show babel route"},
	{daemon: "nhrpd", protocol: "NHRP", title: "Cache", command: "show ip nhrp cache"},
	{daemon: "nhrpd", protocol: "NHRP", title: "Next hop servers", command: "show ip nhrp nhs"},
	{daemon: "ripd", protocol: "RIP", title: "Status", command: "show ip rip status"},
	{daemon: "ripngd", protocol: "RIPng", title: "Status", command: "show ipv6 ripng status"},
}

func collectTables(ctx context.Context, runner Runner, running map[string]bool, sessions bool) []model.Table {
	var tables []model.Table
	for _, source := range tableSources {
		if (source.session != nil) != sessions || !running[source.daemon] {
			continue
		}
		out, err := runner.Run(ctx, source.command)
		if err != nil {
			continue
		}
		if table, ok := buildTable(source, out); ok {
			tables = append(tables, table)
		}
	}
	return tables
}

func buildTable(source tableSource, out []byte) (model.Table, bool) {
	table := model.Table{Protocol: source.protocol, Title: source.title, Session: source.session}
	if !json.Valid(out) {
		raw := strings.TrimSpace(string(out))
		table.Raw = raw
		return table, raw != "" && !strings.HasPrefix(raw, "%")
	}
	columns, rows, err := Flatten(out, source.selectKey)
	table.Columns, table.Rows = columns, dropRows(rows, source.skipPrefix)
	return table, err == nil && len(table.Rows) > 0
}

func dropRows(rows [][]string, prefix string) [][]string {
	if prefix == "" {
		return rows
	}
	var kept [][]string
	for _, row := range rows {
		if !strings.HasPrefix(row[0], prefix) {
			kept = append(kept, row)
		}
	}
	return kept
}
