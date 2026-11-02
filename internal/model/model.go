package model

import (
	"time"
)

type Snapshot struct {
	Node      string    `json:"node"`
	Timestamp time.Time `json:"timestamp"`
	RouterID  string    `json:"routerId,omitempty"`

	Hostname string `json:"hostname,omitempty"`

	IntervalSec float64 `json:"intervalSec"`

	Daemons       []string       `json:"daemons"`
	Interfaces    []Interface    `json:"interfaces"`
	Routes        []Route        `json:"routes"`
	OSPFNeighbors []OSPFNeighbor `json:"ospfNeighbors,omitempty"`
	OSPFLSACount  int            `json:"ospfLsaCount,omitempty"`

	OSPFRouters    []OSPFRouterLSA  `json:"ospfRouters,omitempty"`
	OSPFNetworks   []OSPFNetworkLSA `json:"ospfNetworks,omitempty"`
	BGPPeers       []BGPPeer        `json:"bgpPeers,omitempty"`
	BGPRoutes      []BGPRoute       `json:"bgpRoutes,omitempty"`
	BFDPeers       []BFDPeer        `json:"bfdPeers,omitempty"`
	OSPF6Neighbors []OSPF6Neighbor  `json:"ospf6Neighbors,omitempty"`

	OSPF6Prefixes []OSPF6Prefix  `json:"ospf6Prefixes,omitempty"`
	ISISNeighbors []ISISNeighbor `json:"isisNeighbors,omitempty"`
	ISISRouters   []ISISRouter   `json:"isisRouters,omitempty"`
	RIPSources    []RIPSource    `json:"ripSources,omitempty"`
	VRFRoutes     []Route        `json:"vrfRoutes,omitempty"`
	Version       string         `json:"version,omitempty"`
	Tables        []Table        `json:"tables,omitempty"`
	Probes        []Probe        `json:"probes,omitempty"`

	Config string   `json:"config,omitempty"`
	Errors []string `json:"errors,omitempty"`
}

type Interface struct {
	Name      string   `json:"name"`
	Up        bool     `json:"up"`
	MTU       int      `json:"mtu"`
	SpeedMbps int      `json:"speedMbps,omitempty"`
	Addresses []string `json:"addresses"`
	OSPFCost  int      `json:"ospfCost,omitempty"`
	RxBytes   uint64   `json:"rxBytes"`
	TxBytes   uint64   `json:"txBytes"`
	RxPackets uint64   `json:"rxPackets"`
	TxPackets uint64   `json:"txPackets"`
	RxErrors  uint64   `json:"rxErrors"`
	TxErrors  uint64   `json:"txErrors"`
}

type Route struct {
	Prefix   string `json:"prefix"`
	Protocol string `json:"protocol"`
	Selected bool   `json:"selected"`
	Distance int    `json:"distance"`
	Metric   int    `json:"metric"`

	VRF       string    `json:"vrf,omitempty"`
	NextHop   string    `json:"nextHop,omitempty"`
	Interface string    `json:"interface,omitempty"`
	Connected bool      `json:"connected,omitempty"`
	NextHops  []NextHop `json:"nextHops,omitempty"`
}

type NextHop struct {
	IP        string `json:"ip,omitempty"`
	Interface string `json:"interface,omitempty"`
	Active    bool   `json:"active"`
}

func (r Route) ActiveNextHops() []NextHop {
	var out []NextHop
	for _, nh := range r.NextHops {
		if nh.Active {
			out = append(out, nh)
		}
	}
	if len(out) == 0 {
		return r.NextHops
	}
	return out
}
