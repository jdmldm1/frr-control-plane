package agent

import (
	"time"

	"frr-control-plane/internal/model"
)

const (
	StateUp       = "up"
	StateDegraded = "degraded"
	StateDown     = "down"
)

const (
	StatusHealthy  = "healthy"
	StatusDegraded = "degraded"
	StatusDown     = "down"
	StatusUnknown  = "unknown"
)

const (
	SeenLocal = "local"
	SeenLSDB  = "lsdb"
	SeenRoute = "route"
)

type NodeView struct {
	ID        string     `json:"id"`
	RouterID  string     `json:"routerId"`
	Self      bool       `json:"self"`
	Sources   []string   `json:"sources"`
	Loopback6 string     `json:"loopback6,omitempty"`
	Health    float64    `json:"health"`
	Status    string     `json:"status"`
	Reasons   []string   `json:"reasons,omitempty"`
	Route     *RouteInfo `json:"route,omitempty"`
	Route6    *RouteInfo `json:"route6,omitempty"`

	Daemons       []string  `json:"daemons,omitempty"`
	Roles         []string  `json:"roles,omitempty"`
	OSPFAreas     []string  `json:"ospfAreas,omitempty"`
	LastSeen      time.Time `json:"lastSeen"`
	RouteCount    int       `json:"routeCount,omitempty"`
	NeighborCount int       `json:"neighborCount,omitempty"`
	NeighborsUp   int       `json:"neighborsUp,omitempty"`

	ProbeLatency *float64 `json:"probeLatencyMs,omitempty"`
	ProbeOneWay  *float64 `json:"probeOneWayMs,omitempty"`
	ProbeLoss    *float64 `json:"probeLossPct,omitempty"`

	ProbeLatency6 *float64 `json:"probeLatency6Ms,omitempty"`
	ProbeLoss6    *float64 `json:"probeLoss6Pct,omitempty"`

	Clock string `json:"clock,omitempty"`
}

type RouteInfo struct {
	Prefix   string   `json:"prefix"`
	Protocol string   `json:"protocol"`
	NextHops []string `json:"nextHops,omitempty"`
	Vias     []string `json:"vias,omitempty"`
	Metric   int      `json:"metric"`
}

type LinkView struct {
	ID            string           `json:"id"`
	Source        string           `json:"source"`
	Target        string           `json:"target"`
	Protocol      string           `json:"protocol"`
	Seen          string           `json:"seen"`
	State         string           `json:"state"`
	Reason        string           `json:"reason,omitempty"`
	Cost          float64          `json:"cost"`
	LatencyMs     *float64         `json:"latencyMs,omitempty"`
	OneWayMs      *float64         `json:"oneWayMs,omitempty"`
	JitterMs      *float64         `json:"jitterMs,omitempty"`
	LossPct       *float64         `json:"lossPct,omitempty"`
	ThroughputBps float64          `json:"throughputBps"`
	BFD           *BFDInfo         `json:"bfd,omitempty"`
	BGP           *model.BGPDetail `json:"bgp,omitempty"`
	Note          string           `json:"note,omitempty"`
	Interface     string           `json:"interface,omitempty"`
	PeerAddress   string           `json:"peerAddress,omitempty"`
	UptimeSec     float64          `json:"uptimeSec,omitempty"`
	Flaps         int              `json:"flaps"`
	LastChange    time.Time        `json:"lastChange"`
}

type Topology struct {
	Self        string     `json:"self"`
	FRRVersion  string     `json:"frrVersion,omitempty"`
	GeneratedAt time.Time  `json:"generatedAt"`
	Nodes       []NodeView `json:"nodes"`
	Links       []LinkView `json:"links"`
	Config      Config     `json:"config"`

	LastConvergenceMs *float64 `json:"lastConvergenceMs,omitempty"`

	ConvergenceTiming string `json:"convergenceTiming,omitempty"`

	OpenIncidents int `json:"openIncidents"`
}

type Event struct {
	ID       int64     `json:"id"`
	Time     time.Time `json:"time"`
	Subject  string    `json:"subject"`
	Kind     string    `json:"kind"`
	Type     string    `json:"type"`
	Severity string    `json:"severity"`
	Details  string    `json:"details"`
}

type ReachRow struct {
	Node      string     `json:"node"`
	RouterID  string     `json:"routerId"`
	Reachable bool       `json:"reachable"`
	Route     *RouteInfo `json:"route,omitempty"`
	Graph     bool       `json:"graph"`
	Probed    *bool      `json:"probed"`
	LatencyMs *float64   `json:"latencyMs,omitempty"`
	OneWayMs  *float64   `json:"oneWayMs,omitempty"`
	LossPct   *float64   `json:"lossPct,omitempty"`
	FwdLoss   *float64   `json:"forwardLossPct,omitempty"`
	RevLoss   *float64   `json:"reverseLossPct,omitempty"`

	Route6     *RouteInfo `json:"route6,omitempty"`
	Reachable6 *bool      `json:"reachable6,omitempty"`
	Latency6Ms *float64   `json:"latency6Ms,omitempty"`
	Loss6Pct   *float64   `json:"loss6Pct,omitempty"`
}

type Reachability struct {
	Self string     `json:"self"`
	Rows []ReachRow `json:"rows"`
}

type LinkSample struct {
	Time          time.Time `json:"t"`
	State         string    `json:"state"`
	LatencyMs     *float64  `json:"latencyMs,omitempty"`
	OneWayMs      *float64  `json:"oneWayMs,omitempty"`
	JitterMs      *float64  `json:"jitterMs,omitempty"`
	LossPct       *float64  `json:"lossPct,omitempty"`
	ThroughputBps float64   `json:"throughputBps"`
}

type NodeSample struct {
	Time       time.Time `json:"t"`
	Health     float64   `json:"health"`
	RouteCount int       `json:"routeCount"`
	LatencyMs  *float64  `json:"latencyMs,omitempty"`
}

type NodeDetail struct {
	Node     NodeView        `json:"node"`
	Snapshot *model.Snapshot `json:"snapshot,omitempty"`
	Links    []LinkView      `json:"links"`
	Events   []Event         `json:"events"`
}

type BFDInfo struct {
	Status     string  `json:"status"`
	DetectMs   int     `json:"detectMs"`
	TxMs       int     `json:"txMs"`
	RxMs       int     `json:"rxMs"`
	Multiplier int     `json:"multiplier"`
	UptimeSec  float64 `json:"uptimeSec,omitempty"`
}
