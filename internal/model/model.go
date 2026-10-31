// Package model holds the types shared by the collector agent and the backend.
package model

import "time"

// Position is a node's geographic location.
type Position struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Snapshot is one point-in-time report from a collector agent about its local FRR instance.
type Snapshot struct {
	Node      string    `json:"node"`
	Timestamp time.Time `json:"timestamp"`
	RouterID  string    `json:"routerId,omitempty"`
	Position  *Position `json:"position,omitempty"`
	// IntervalSec is the collector's polling interval, used by the backend to judge freshness.
	IntervalSec float64 `json:"intervalSec"`

	Daemons       []string       `json:"daemons"`
	Interfaces    []Interface    `json:"interfaces"`
	Routes        []Route        `json:"routes"`
	OSPFNeighbors []OSPFNeighbor `json:"ospfNeighbors,omitempty"`
	OSPFLSACount  int            `json:"ospfLsaCount,omitempty"`
	// The OSPF link-state database: the area topology as this node knows it.
	OSPFRouters    []OSPFRouterLSA  `json:"ospfRouters,omitempty"`
	OSPFNetworks   []OSPFNetworkLSA `json:"ospfNetworks,omitempty"`
	BGPPeers       []BGPPeer        `json:"bgpPeers,omitempty"`
	BGPRoutes      []BGPRoute       `json:"bgpRoutes,omitempty"`
	BFDPeers       []BFDPeer        `json:"bfdPeers,omitempty"`
	OSPF6Neighbors []OSPF6Neighbor  `json:"ospf6Neighbors,omitempty"`
	Probes         []Probe          `json:"probes,omitempty"`
	// Config is the running configuration ("show running-config").
	Config string   `json:"config,omitempty"`
	Errors []string `json:"errors,omitempty"`
}

// Interface is a network interface as reported by zebra (plus kernel counters).
type Interface struct {
	Name      string   `json:"name"`
	Up        bool     `json:"up"`
	MTU       int      `json:"mtu"`
	Addresses []string `json:"addresses"` // CIDR form, e.g. 10.10.12.1/24
	OSPFCost  int      `json:"ospfCost,omitempty"`
	RxBytes   uint64   `json:"rxBytes"`
	TxBytes   uint64   `json:"txBytes"`
	RxPackets uint64   `json:"rxPackets"`
	TxPackets uint64   `json:"txPackets"`
	RxErrors  uint64   `json:"rxErrors"`
	TxErrors  uint64   `json:"txErrors"`
}

// Route is one installed (or candidate) route from "show ip route json".
type Route struct {
	Prefix   string `json:"prefix"`
	Protocol string `json:"protocol"`
	Selected bool   `json:"selected"`
	Distance int    `json:"distance"`
	Metric   int    `json:"metric"`
	// NextHop and Interface are the first active next hop, kept for convenience;
	// NextHops lists all of them (several for ECMP routes).
	NextHop   string    `json:"nextHop,omitempty"`
	Interface string    `json:"interface,omitempty"`
	Connected bool      `json:"connected,omitempty"`
	NextHops  []NextHop `json:"nextHops,omitempty"`
}

// NextHop is one next hop of a route.
type NextHop struct {
	IP        string `json:"ip,omitempty"`
	Interface string `json:"interface,omitempty"`
	Active    bool   `json:"active"`
}

// ActiveNextHops returns the next hops in use (all of them if none is marked active).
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

// OSPFNeighbor is one OSPF adjacency.
type OSPFNeighbor struct {
	RouterID  string  `json:"routerId"`
	State     string  `json:"state"` // e.g. "Full/DR"
	Address   string  `json:"address"`
	Interface string  `json:"interface"`
	UptimeSec float64 `json:"uptimeSec,omitempty"`
}

// Full reports whether the adjacency is fully established.
func (n OSPFNeighbor) Full() bool {
	return len(n.State) >= 4 && n.State[:4] == "Full"
}

// OSPFRouterLSA is one router-LSA: a router and its advertised links.
type OSPFRouterLSA struct {
	RouterID string           `json:"routerId"`
	Links    []OSPFRouterLink `json:"links"`
}

// OSPFRouterLink is one link inside a router-LSA.
type OSPFRouterLink struct {
	// Type is "transit", "p2p", "stub" or "virtual".
	Type string `json:"type"`
	// ID is the DR address (transit), neighbor router ID (p2p) or network (stub).
	ID string `json:"id"`
	// Data is the router's interface address (transit, p2p) or mask (stub).
	Data   string `json:"data"`
	Metric int    `json:"metric"`
}

// OSPFNetworkLSA is one network-LSA: a transit network and the routers on it.
type OSPFNetworkLSA struct {
	DR      string   `json:"dr"` // link state ID = DR interface address
	Mask    int      `json:"mask"`
	Routers []string `json:"routers"`
}

// BGPPeer is one BGP session from "show bgp summary json", enriched with the
// peer's router ID and hostname from "show bgp neighbors json".
type BGPPeer struct {
	Address          string  `json:"address"`
	RouterID         string  `json:"routerId,omitempty"`
	Hostname         string  `json:"hostname,omitempty"`
	RemoteAS         int64   `json:"remoteAs"`
	State            string  `json:"state"`
	PrefixesReceived int     `json:"prefixesReceived"`
	UptimeSec        float64 `json:"uptimeSec"`
}

// Established reports whether the session is up.
func (p BGPPeer) Established() bool { return p.State == "Established" }

// BGPRoute is a best path from "show ip bgp json".
type BGPRoute struct {
	Prefix  string `json:"prefix"`
	NextHop string `json:"nextHop"`
	ASPath  string `json:"asPath"`
}

// Probe is the result of an active measurement toward one address.
type Probe struct {
	Address string `json:"address"`
	// Kind is "link" for a directly connected neighbor, "e2e" for a remote node loopback.
	Kind      string  `json:"kind"`
	Sent      int     `json:"sent"`
	Received  int     `json:"received"`
	LatencyMs float64 `json:"latencyMs"` // mean round-trip time
	JitterMs  float64 `json:"jitterMs"`
	LossPct   float64 `json:"lossPct"`
	// ForwardMs is the mean one-way delay toward Address, set only when the
	// clocks look synchronized (every sample was within 0..RTT).
	ForwardMs *float64 `json:"forwardMs,omitempty"`
	// Clock is "synced" when every one-way sample was plausible, "unsynced"
	// when some were not (so ForwardMs is withheld), empty with no replies.
	Clock string `json:"clock,omitempty"`
	// Directional loss, from the responder's count of packets it received.
	// Nil when the split could not be measured (no reply at all).
	ForwardLossPct *float64 `json:"forwardLossPct,omitempty"`
	ReverseLossPct *float64 `json:"reverseLossPct,omitempty"`
}

// BFDPeer is one BFD session from "show bfd peers json".
type BFDPeer struct {
	Peer       string  `json:"peer"`
	Local      string  `json:"local,omitempty"`
	Interface  string  `json:"interface,omitempty"`
	Status     string  `json:"status"` // up, down, init, shutdown
	UptimeSec  float64 `json:"uptimeSec,omitempty"`
	RxMs       int     `json:"rxMs,omitempty"`
	TxMs       int     `json:"txMs,omitempty"`
	Multiplier int     `json:"multiplier,omitempty"`
}

// OSPF6Neighbor is one OSPFv3 adjacency (peers use link-local addresses).
type OSPF6Neighbor struct {
	RouterID  string  `json:"routerId"`
	State     string  `json:"state"`
	Interface string  `json:"interface"`
	UptimeSec float64 `json:"uptimeSec,omitempty"`
}

// Full reports whether the adjacency is fully established.
func (n OSPF6Neighbor) Full() bool { return len(n.State) >= 4 && n.State[:4] == "Full" }

// ProbeTarget names a remote node and the address to probe.
type ProbeTarget struct {
	Node    string `json:"node"`
	Address string `json:"address"`
}

// TraceHop is one hop of a traceroute.
type TraceHop struct {
	TTL     int     `json:"ttl"`
	Address string  `json:"address,omitempty"` // empty: no answer at this TTL
	RTTMs   float64 `json:"rttMs,omitempty"`
}

// TraceFlow is one traceroute flow. Flows use different source ports, so
// with ECMP they can take different paths.
type TraceFlow struct {
	SrcPort int        `json:"srcPort"`
	Hops    []TraceHop `json:"hops"`
	Reached bool       `json:"reached"`
}
