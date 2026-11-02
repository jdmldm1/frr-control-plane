package collector

import (
	"encoding/json"
	"fmt"
	"frr-control-plane/internal/model"
	"sort"
	"strings"
)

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

			n.Interface, _, _ = strings.Cut(e.IfaceName, ":")
			out = append(out, n)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].RouterID < out[b].RouterID })
	return out, nil
}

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

func ParseOSPFRouterLSAs(data []byte) ([]model.OSPFRouterLSA, error) {
	var raw struct {
		RouterLinkStates struct {
			Areas map[string][]struct {
				AdvertisingRouter string `json:"advertisingRouter"`
				ABR               bool   `json:"abr"`
				ASBR              bool   `json:"asbr"`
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
	for area, lsas := range raw.RouterLinkStates.Areas {
		for _, l := range lsas {
			r, ok := byRouter[l.AdvertisingRouter]
			if !ok {
				r = &model.OSPFRouterLSA{RouterID: l.AdvertisingRouter}
				byRouter[l.AdvertisingRouter] = r
			}
			r.ABR, r.ASBR = r.ABR || l.ABR, r.ASBR || l.ASBR
			r.Areas = append(r.Areas, area)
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

func ParseOSPFNetworkLSAs(data []byte) ([]model.OSPFNetworkLSA, error) {
	type attached map[string]struct {
		AttachedRouterID string `json:"attachedRouterId"`
	}
	var raw struct {
		NetworkLinkStates struct {
			Areas map[string][]struct {
				LinkStateID string `json:"linkStateId"`
				NetworkMask int    `json:"networkMask"`
				// FRR really spells this key "attchedRouters".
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

func parseClock(s string) float64 {
	var h, m, sec int
	if n, _ := fmt.Sscanf(s, "%d:%d:%d", &h, &m, &sec); n == 3 {
		return float64(h*3600 + m*60 + sec)
	}
	return 0
}

func ParseOSPF6Prefixes(data []byte) ([]model.OSPF6Prefix, error) {
	var raw struct {
		Areas []struct {
			LSA []struct {
				AdvRouter string `json:"advRouter"`
				Payload   string `json:"payload"`
			} `json:"lsa"`
		} `json:"areaScopedLinkStateDb"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse ospf6 intra-prefix: %w", err)
	}
	var out []model.OSPF6Prefix
	for _, a := range raw.Areas {
		for _, l := range a.LSA {
			if l.AdvRouter != "" && strings.Contains(l.Payload, "/") {
				out = append(out, model.OSPF6Prefix{Router: l.AdvRouter, Prefix: l.Payload})
			}
		}
	}
	return out, nil
}
