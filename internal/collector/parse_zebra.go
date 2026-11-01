package collector

import (
	"encoding/json"
	"fmt"
	"frr-control-plane/internal/model"
	"sort"
	"strings"
)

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

func HostnameFrom(config string) string {
	for _, l := range strings.Split(config, "\n") {
		if h, ok := strings.CutPrefix(strings.TrimSpace(l), "hostname "); ok {
			return strings.TrimSpace(h)
		}
	}
	return ""
}
