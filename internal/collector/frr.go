// Package collector queries a local FRR instance through vtysh and builds snapshots.
package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"frr-metrics/internal/model"
)

// Runner executes one vtysh command and returns its stdout.
type Runner interface {
	Run(ctx context.Context, command string) ([]byte, error)
}

// VtyshRunner shells out to the vtysh binary.
type VtyshRunner struct {
	Path string // defaults to "vtysh"
}

func (r VtyshRunner) Run(ctx context.Context, command string) ([]byte, error) {
	path := r.Path
	if path == "" {
		path = "vtysh"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-c", command).Output()
	if err != nil {
		return nil, fmt.Errorf("vtysh -c %q: %w", command, err)
	}
	return out, nil
}

// knownDaemons are the FRR daemons we recognize in "show daemons" output.
var knownDaemons = map[string]bool{
	"zebra": true, "mgmtd": true, "staticd": true, "ospfd": true, "ospf6d": true,
	"bgpd": true, "isisd": true, "ripd": true, "ripngd": true, "bfdd": true,
	"ldpd": true, "pimd": true, "eigrpd": true, "babeld": true, "fabricd": true,
	"pathd": true, "vrrpd": true, "nhrpd": true, "sharpd": true, "pbrd": true,
}

// DetectDaemons parses "show daemons", which prints a space-separated list.
func DetectDaemons(ctx context.Context, r Runner) ([]string, error) {
	out, err := r.Run(ctx, "show daemons")
	if err != nil {
		return nil, err
	}
	var ds []string
	for _, f := range strings.Fields(string(out)) {
		if knownDaemons[f] {
			ds = append(ds, f)
		}
	}
	sort.Strings(ds)
	return ds, nil
}

// ParseInterfaces parses "show interface json".
func ParseInterfaces(data []byte) ([]model.Interface, error) {
	var raw map[string]struct {
		OperationalStatus string `json:"operationalStatus"`
		MTU               int    `json:"mtu"`
		IPAddresses       []struct {
			Address string `json:"address"`
		} `json:"ipAddresses"`
		InputPackets  uint64 `json:"inputPackets"`
		InputBytes    uint64 `json:"inputBytes"`
		InputErrors   uint64 `json:"inputErrors"`
		OutputPackets uint64 `json:"outputPackets"`
		OutputBytes   uint64 `json:"outputBytes"`
		OutputErrors  uint64 `json:"outputErrors"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse interfaces: %w", err)
	}
	ifs := make([]model.Interface, 0, len(raw))
	for name, r := range raw {
		i := model.Interface{
			Name: name, Up: r.OperationalStatus == "up", MTU: r.MTU,
			RxBytes: r.InputBytes, TxBytes: r.OutputBytes,
			RxPackets: r.InputPackets, TxPackets: r.OutputPackets,
			RxErrors: r.InputErrors, TxErrors: r.OutputErrors,
		}
		for _, a := range r.IPAddresses {
			i.Addresses = append(i.Addresses, a.Address)
		}
		ifs = append(ifs, i)
	}
	sort.Slice(ifs, func(a, b int) bool { return ifs[a].Name < ifs[b].Name })
	return ifs, nil
}

// ParseRoutes parses "show ip route json" or "show ipv6 route json":
// prefix -> list of route entries.
func ParseRoutes(data []byte) ([]model.Route, error) {
	var raw map[string][]struct {
		Prefix   string `json:"prefix"`
		Protocol string `json:"protocol"`
		Selected bool   `json:"selected"`
		Distance int    `json:"distance"`
		Metric   int    `json:"metric"`
		Nexthops []struct {
			IP                string `json:"ip"`
			InterfaceName     string `json:"interfaceName"`
			Active            bool   `json:"active"`
			DirectlyConnected bool   `json:"directlyConnected"`
		} `json:"nexthops"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse routes: %w", err)
	}
	var routes []model.Route
	for prefix, entries := range raw {
		for _, e := range entries {
			r := model.Route{
				Prefix: prefix, Protocol: e.Protocol, Selected: e.Selected,
				Distance: e.Distance, Metric: e.Metric,
			}
			for _, nh := range e.Nexthops {
				r.NextHops = append(r.NextHops, model.NextHop{IP: nh.IP, Interface: nh.InterfaceName, Active: nh.Active})
			}
			// NextHop/Interface: the first active next hop (ECMP routes have several).
			for _, nh := range e.Nexthops {
				if nh.Active || len(e.Nexthops) == 1 {
					r.NextHop, r.Interface, r.Connected = nh.IP, nh.InterfaceName, nh.DirectlyConnected
					break
				}
			}
			routes = append(routes, r)
		}
	}
	sort.Slice(routes, func(a, b int) bool { return routes[a].Prefix < routes[b].Prefix })
	return routes, nil
}

// ParseOSPFNeighbors parses "show ip ospf neighbor json". Newer FRR nests
// neighbors under a "neighbors" key; older releases put them at the top level.
func ParseOSPFNeighbors(data []byte) ([]model.OSPFNeighbor, error) {
	type entry struct {
		NbrState      string  `json:"nbrState"`
		State         string  `json:"state"`
		IfaceAddress  string  `json:"ifaceAddress"`
		Address       string  `json:"address"`
		IfaceName     string  `json:"ifaceName"`
		UpTimeInMsec  float64 `json:"upTimeInMsec"`
		NeighborIPRaw string  `json:"neighborIp"`
	}
	var wrapped struct {
		Neighbors map[string][]entry `json:"neighbors"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return nil, fmt.Errorf("parse ospf neighbors: %w", err)
	}
	nbrs := wrapped.Neighbors
	if nbrs == nil {
		var flat map[string]json.RawMessage
		if err := json.Unmarshal(data, &flat); err != nil {
			return nil, fmt.Errorf("parse ospf neighbors: %w", err)
		}
		nbrs = map[string][]entry{}
		for k, v := range flat {
			var es []entry
			if json.Unmarshal(v, &es) == nil {
				nbrs[k] = es
			}
		}
	}
	var out []model.OSPFNeighbor
	for rid, es := range nbrs {
		for _, e := range es {
			n := model.OSPFNeighbor{RouterID: rid, State: firstNonEmpty(e.NbrState, e.State),
				Address: firstNonEmpty(e.IfaceAddress, e.Address, e.NeighborIPRaw), UptimeSec: e.UpTimeInMsec / 1000}
			// ifaceName looks like "eth1:10.10.12.1".
			n.Interface, _, _ = strings.Cut(e.IfaceName, ":")
			out = append(out, n)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].RouterID < out[b].RouterID })
	return out, nil
}

// ParseOSPFInterfaceCosts parses "show ip ospf interface json" into name -> cost.
func ParseOSPFInterfaceCosts(data []byte) (map[string]int, error) {
	type iface struct {
		Cost int `json:"cost"`
	}
	var wrapped struct {
		Interfaces map[string]iface `json:"interfaces"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return nil, fmt.Errorf("parse ospf interfaces: %w", err)
	}
	ifs := wrapped.Interfaces
	if ifs == nil {
		var flat map[string]json.RawMessage
		if err := json.Unmarshal(data, &flat); err != nil {
			return nil, err
		}
		ifs = map[string]iface{}
		for k, v := range flat {
			var i iface
			if json.Unmarshal(v, &i) == nil && i.Cost > 0 {
				ifs[k] = i
			}
		}
	}
	costs := make(map[string]int, len(ifs))
	for k, v := range ifs {
		costs[k] = v.Cost
	}
	return costs, nil
}

// CountOSPFLSAs counts LSAs in "show ip ospf database json" by walking every
// array of objects that carries an "lsId" field. The JSON layout differs
// between FRR releases, so this stays deliberately generic.
func CountOSPFLSAs(data []byte) (int, error) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return 0, fmt.Errorf("parse ospf database: %w", err)
	}
	var walk func(any) int
	walk = func(v any) int {
		n := 0
		switch t := v.(type) {
		case map[string]any:
			if _, ok := t["lsId"]; ok {
				return 1
			}
			for _, c := range t {
				n += walk(c)
			}
		case []any:
			for _, c := range t {
				n += walk(c)
			}
		}
		return n
	}
	return walk(v), nil
}

// ParseBGPSummary parses "show bgp summary json".
func ParseBGPSummary(data []byte) ([]model.BGPPeer, error) {
	type peer struct {
		RemoteAs       int64   `json:"remoteAs"`
		State          string  `json:"state"`
		PfxRcd         int     `json:"pfxRcd"`
		PeerUptimeMsec float64 `json:"peerUptimeMsec"`
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse bgp summary: %w", err)
	}
	seen := map[string]bool{}
	var out []model.BGPPeer
	for _, afi := range raw { // ipv4Unicast, ipv6Unicast, ...
		var a struct {
			Peers map[string]peer `json:"peers"`
		}
		if json.Unmarshal(afi, &a) != nil {
			continue
		}
		for addr, p := range a.Peers {
			if seen[addr] {
				continue
			}
			seen[addr] = true
			out = append(out, model.BGPPeer{Address: addr, RemoteAS: p.RemoteAs, State: p.State,
				PrefixesReceived: p.PfxRcd, UptimeSec: p.PeerUptimeMsec / 1000})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Address < out[b].Address })
	return out, nil
}

// ParseBGPRoutes parses "show ip bgp json", keeping only best paths.
func ParseBGPRoutes(data []byte) ([]model.BGPRoute, error) {
	var raw struct {
		Routes map[string][]struct {
			Valid    bool   `json:"valid"`
			Bestpath bool   `json:"bestpath"`
			Path     string `json:"path"`
			Nexthops []struct {
				IP string `json:"ip"`
			} `json:"nexthops"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse bgp routes: %w", err)
	}
	var out []model.BGPRoute
	for prefix, paths := range raw.Routes {
		for _, p := range paths {
			if !p.Bestpath {
				continue
			}
			r := model.BGPRoute{Prefix: prefix, ASPath: p.Path}
			if len(p.Nexthops) > 0 {
				r.NextHop = p.Nexthops[0].IP
			}
			out = append(out, r)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Prefix < out[b].Prefix })
	return out, nil
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// ParseOSPFRouterLSAs parses "show ip ospf database router json".
func ParseOSPFRouterLSAs(data []byte) ([]model.OSPFRouterLSA, error) {
	var raw struct {
		RouterLinkStates struct {
			Areas map[string][]struct {
				AdvertisingRouter string `json:"advertisingRouter"`
				RouterLinks       map[string]struct {
					LinkType                string `json:"linkType"`
					DesignatedRouterAddress string `json:"designatedRouterAddress"`
					RouterInterfaceAddress  string `json:"routerInterfaceAddress"`
					NeighborRouterID        string `json:"neighborRouterId"`
					NetworkAddress          string `json:"networkAddress"`
					NetworkMask             string `json:"networkMask"`
					Tos0Metric              int    `json:"tos0Metric"`
				} `json:"routerLinks"`
			} `json:"areas"`
		} `json:"routerLinkStates"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse ospf router lsas: %w", err)
	}
	byRouter := map[string]*model.OSPFRouterLSA{}
	for _, lsas := range raw.RouterLinkStates.Areas {
		for _, l := range lsas {
			r, ok := byRouter[l.AdvertisingRouter]
			if !ok {
				r = &model.OSPFRouterLSA{RouterID: l.AdvertisingRouter}
				byRouter[l.AdvertisingRouter] = r
			}
			for _, k := range sortedKeys(l.RouterLinks) {
				rl := l.RouterLinks[k]
				lt := strings.ToLower(rl.LinkType)
				link := model.OSPFRouterLink{Metric: rl.Tos0Metric}
				switch {
				case strings.Contains(lt, "transit"):
					link.Type, link.ID, link.Data = "transit", rl.DesignatedRouterAddress, rl.RouterInterfaceAddress
				case strings.Contains(lt, "point-to-point"):
					link.Type, link.ID, link.Data = "p2p", rl.NeighborRouterID, rl.RouterInterfaceAddress
				case strings.Contains(lt, "virtual"):
					link.Type, link.ID, link.Data = "virtual", rl.NeighborRouterID, rl.RouterInterfaceAddress
				default:
					link.Type, link.ID, link.Data = "stub", rl.NetworkAddress, rl.NetworkMask
				}
				r.Links = append(r.Links, link)
			}
		}
	}
	out := make([]model.OSPFRouterLSA, 0, len(byRouter))
	for _, k := range sortedKeys(byRouter) {
		out = append(out, *byRouter[k])
	}
	return out, nil
}

// ParseOSPFNetworkLSAs parses "show ip ospf database network json". Note
// FRR's JSON key really is spelled "attchedRouters".
func ParseOSPFNetworkLSAs(data []byte) ([]model.OSPFNetworkLSA, error) {
	type attached map[string]struct {
		AttachedRouterID string `json:"attachedRouterId"`
	}
	var raw struct {
		NetworkLinkStates struct {
			Areas map[string][]struct {
				LinkStateID     string   `json:"linkStateId"`
				NetworkMask     int      `json:"networkMask"`
				AttchedRouters  attached `json:"attchedRouters"`
				AttachedRouters attached `json:"attachedRouters"`
			} `json:"areas"`
		} `json:"networkLinkStates"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse ospf network lsas: %w", err)
	}
	var out []model.OSPFNetworkLSA
	for _, lsas := range raw.NetworkLinkStates.Areas {
		for _, l := range lsas {
			n := model.OSPFNetworkLSA{DR: l.LinkStateID, Mask: l.NetworkMask}
			for _, m := range []attached{l.AttchedRouters, l.AttachedRouters} {
				for _, k := range sortedKeys(m) {
					n.Routers = append(n.Routers, firstNonEmpty(m[k].AttachedRouterID, k))
				}
			}
			out = append(out, n)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].DR < out[b].DR })
	return out, nil
}

// BGPNeighborInfo is the identity of a BGP peer from "show bgp neighbors json".
type BGPNeighborInfo struct {
	RouterID string
	Hostname string
}

// ParseBGPNeighbors parses "show bgp neighbors json" into address -> identity.
func ParseBGPNeighbors(data []byte) (map[string]BGPNeighborInfo, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse bgp neighbors: %w", err)
	}
	out := map[string]BGPNeighborInfo{}
	for addr, v := range raw {
		var n struct {
			RemoteRouterID string `json:"remoteRouterId"`
			Hostname       string `json:"hostname"`
		}
		if json.Unmarshal(v, &n) == nil && (n.RemoteRouterID != "" || n.Hostname != "") {
			if n.RemoteRouterID == "0.0.0.0" {
				n.RemoteRouterID = ""
			}
			out[addr] = BGPNeighborInfo{RouterID: n.RemoteRouterID, Hostname: n.Hostname}
		}
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// ParseBFDPeers parses "show bfd peers json".
func ParseBFDPeers(data []byte) ([]model.BFDPeer, error) {
	var raw []struct {
		Peer             string  `json:"peer"`
		Local            string  `json:"local"`
		Interface        string  `json:"interface"`
		Status           string  `json:"status"`
		Uptime           float64 `json:"uptime"`
		ReceiveInterval  int     `json:"receive-interval"`
		TransmitInterval int     `json:"transmit-interval"`
		DetectMultiplier int     `json:"detect-multiplier"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse bfd peers: %w", err)
	}
	out := make([]model.BFDPeer, 0, len(raw))
	for _, p := range raw {
		out = append(out, model.BFDPeer{Peer: p.Peer, Local: p.Local, Interface: p.Interface, Status: p.Status,
			UptimeSec: p.Uptime, RxMs: p.ReceiveInterval, TxMs: p.TransmitInterval, Multiplier: p.DetectMultiplier})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Peer < out[b].Peer })
	return out, nil
}

// ParseOSPF6Neighbors parses "show ipv6 ospf6 neighbor json".
func ParseOSPF6Neighbors(data []byte) ([]model.OSPF6Neighbor, error) {
	var raw struct {
		Neighbors []struct {
			NeighborID    string `json:"neighborId"`
			State         string `json:"state"`
			Duration      string `json:"duration"`
			InterfaceName string `json:"interfaceName"`
		} `json:"neighbors"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse ospf6 neighbors: %w", err)
	}
	out := make([]model.OSPF6Neighbor, 0, len(raw.Neighbors))
	for _, n := range raw.Neighbors {
		out = append(out, model.OSPF6Neighbor{RouterID: n.NeighborID, State: n.State, Interface: n.InterfaceName,
			UptimeSec: parseClock(n.Duration)})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].RouterID < out[b].RouterID })
	return out, nil
}

// parseClock turns FRR's "hh:mm:ss" durations into seconds (0 if unknown).
func parseClock(s string) float64 {
	var h, m, sec int
	if n, _ := fmt.Sscanf(s, "%d:%d:%d", &h, &m, &sec); n == 3 {
		return float64(h*3600 + m*60 + sec)
	}
	return 0
}

// CleanConfig drops the volatile header vtysh prints before the configuration
// ("Building configuration...", "Current configuration:", blank lines), so
// identical configs compare equal.
func CleanConfig(s string) string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(l)
		if len(out) == 0 && (t == "" || t == "!" || strings.HasPrefix(t, "Building configuration") || strings.HasPrefix(t, "Current configuration")) {
			continue
		}
		out = append(out, strings.TrimRight(l, " \t"))
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}
