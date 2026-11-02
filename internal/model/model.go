package model

import (
	"strings"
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

type OSPFNeighbor struct {
	RouterID  string  `json:"routerId"`
	State     string  `json:"state"`
	Address   string  `json:"address"`
	Interface string  `json:"interface"`
	UptimeSec float64 `json:"uptimeSec,omitempty"`
}

func (n OSPFNeighbor) Full() bool {
	return len(n.State) >= 4 && n.State[:4] == "Full"
}

type OSPFRouterLSA struct {
	RouterID string           `json:"routerId"`
	Areas    []string         `json:"areas,omitempty"`
	ABR      bool             `json:"abr,omitempty"`
	ASBR     bool             `json:"asbr,omitempty"`
	Links    []OSPFRouterLink `json:"links"`
}

type OSPFRouterLink struct {
	Type string `json:"type"`

	ID string `json:"id"`

	Data   string `json:"data"`
	Metric int    `json:"metric"`
}

type OSPFNetworkLSA struct {
	DR      string   `json:"dr"`
	Mask    int      `json:"mask"`
	Routers []string `json:"routers"`
}

type BGPPeer struct {
	Address          string     `json:"address"`
	RouterID         string     `json:"routerId,omitempty"`
	Hostname         string     `json:"hostname,omitempty"`
	RemoteAS         int64      `json:"remoteAs"`
	State            string     `json:"state"`
	PrefixesReceived int        `json:"prefixesReceived"`
	UptimeSec        float64    `json:"uptimeSec"`
	Detail           *BGPDetail `json:"detail,omitempty"`
}

func (p BGPPeer) Established() bool { return p.State == "Established" }

type BGPDetail struct {
	LocalAS                int64  `json:"localAs"`
	External               bool   `json:"external"`
	HoldSec                int    `json:"holdSec"`
	KeepaliveSec           int    `json:"keepaliveSec"`
	ConnectionsEstablished int    `json:"connectionsEstablished"`
	ConnectionsDropped     int    `json:"connectionsDropped"`
	LastResetReason        string `json:"lastResetReason,omitempty"`
	PrefixesAccepted       int    `json:"prefixesAccepted"`
	PrefixesSent           int    `json:"prefixesSent"`
	NotificationsSent      int    `json:"notificationsSent"`
	NotificationsReceived  int    `json:"notificationsReceived"`
}

type BGPRoute struct {
	Prefix  string `json:"prefix"`
	NextHop string `json:"nextHop"`
	ASPath  string `json:"asPath"`
}

type Probe struct {
	Address string `json:"address"`

	Kind      string  `json:"kind"`
	Sent      int     `json:"sent"`
	Received  int     `json:"received"`
	LatencyMs float64 `json:"latencyMs"`
	JitterMs  float64 `json:"jitterMs"`
	LossPct   float64 `json:"lossPct"`

	ForwardMs *float64 `json:"forwardMs,omitempty"`

	Clock string `json:"clock,omitempty"`

	ForwardLossPct *float64 `json:"forwardLossPct,omitempty"`
	ReverseLossPct *float64 `json:"reverseLossPct,omitempty"`
}

type BFDPeer struct {
	Peer             string  `json:"peer"`
	Local            string  `json:"local,omitempty"`
	Interface        string  `json:"interface,omitempty"`
	Status           string  `json:"status"`
	UptimeSec        float64 `json:"uptimeSec,omitempty"`
	RxMs             int     `json:"rxMs,omitempty"`
	TxMs             int     `json:"txMs,omitempty"`
	Multiplier       int     `json:"multiplier,omitempty"`
	RemoteTxMs       int     `json:"remoteTxMs,omitempty"`
	RemoteMultiplier int     `json:"remoteMultiplier,omitempty"`
}

func (b BFDPeer) DetectMs() int {
	multiplier := b.Multiplier
	if b.RemoteMultiplier > 0 {
		multiplier = b.RemoteMultiplier
	}
	return max(b.RxMs, b.RemoteTxMs) * multiplier
}

type OSPF6Neighbor struct {
	RouterID  string  `json:"routerId"`
	State     string  `json:"state"`
	Interface string  `json:"interface"`
	UptimeSec float64 `json:"uptimeSec,omitempty"`
}

func (n OSPF6Neighbor) Full() bool { return len(n.State) >= 4 && n.State[:4] == "Full" }

type ProbeTarget struct {
	Node    string `json:"node"`
	Address string `json:"address"`
}

type TraceHop struct {
	TTL     int     `json:"ttl"`
	Address string  `json:"address,omitempty"`
	RTTMs   float64 `json:"rttMs,omitempty"`
}

type TraceFlow struct {
	SrcPort int        `json:"srcPort"`
	Hops    []TraceHop `json:"hops"`
	Reached bool       `json:"reached"`
}

type OSPF6Prefix struct {
	Router string `json:"router"`
	Prefix string `json:"prefix"`
}

type ISISNeighbor struct {
	System    string `json:"system"`
	State     string `json:"state"`
	Interface string `json:"interface"`
	Level     int    `json:"level"`
	Address   string `json:"address,omitempty"`
}

func (n ISISNeighbor) Up() bool { return n.State == "Up" }

type ISISRouter struct {
	Hostname  string   `json:"hostname"`
	RouterID  string   `json:"routerId,omitempty"`
	Neighbors []string `json:"neighbors,omitempty"`
	Metrics   []int    `json:"metrics,omitempty"`
}

type RIPSource struct {
	Address string `json:"address"`
}

type SessionShape struct {
	State    string   `json:"state,omitempty"`
	Up       []string `json:"up,omitempty"`
	Peer     string   `json:"peer,omitempty"`
	RouterID string   `json:"routerId,omitempty"`
}

type Table struct {
	Protocol string        `json:"protocol"`
	Title    string        `json:"title"`
	Columns  []string      `json:"columns,omitempty"`
	Rows     [][]string    `json:"rows,omitempty"`
	Raw      string        `json:"raw,omitempty"`
	Session  *SessionShape `json:"session,omitempty"`
}

func (t Table) Column(name string) int {
	for i, c := range t.Columns {
		if c == name {
			return i
		}
	}
	return -1
}

type Session struct {
	Protocol string
	Key      string
	Peer     string
	RouterID string
	State    string
	Up       bool
}

// A trailing * matches any state with that prefix, e.g. "Full*" for Full/DR and Full/Backup.
func stateMatches(pattern, state string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
		return len(state) >= len(prefix) && strings.EqualFold(state[:len(prefix)], prefix)
	}
	return strings.EqualFold(pattern, state)
}

func (t Table) Sessions() []Session {
	if t.Session == nil {
		return nil
	}
	cell := func(row []string, column string) string {
		if i := t.Column(column); i >= 0 && column != "" {
			return row[i]
		}
		return ""
	}
	var out []Session
	for _, row := range t.Rows {
		s := Session{Protocol: t.Protocol, Peer: cell(row, t.Session.Peer), RouterID: cell(row, t.Session.RouterID), State: cell(row, t.Session.State)}
		if s.RouterID == "0.0.0.0" {
			s.RouterID = ""
		}
		s.Up = t.Session.State == ""
		for _, up := range t.Session.Up {
			s.Up = s.Up || stateMatches(up, s.State)
		}
		s.Key = strings.Join(row[:min(2, len(row))], "/")
		out = append(out, s)
	}
	return out
}
