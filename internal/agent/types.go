// Package agent is the per-node monitor: it turns snapshots of the local FRR
// instance into this node's view of the network (its own links measured
// directly, the rest learned from the OSPF database, BGP and the routing
// table), computes health, reachability and shortest paths, and serves them
// to the node's dashboard.
package agent

import (
	"time"

	"frr-metrics/internal/model"
)

// Config holds tunable thresholds and costs.
type Config struct {
	// Link is "degraded" above either of these.
	DegradedLatencyMs float64 `json:"degradedLatencyMs"`
	DegradedLossPct   float64 `json:"degradedLossPct"`
	// A remote node is degraded when the end-to-end RTT to it exceeds this
	// (multi-hop paths are naturally slower than one link).
	DegradedE2ELatencyMs float64 `json:"degradedE2eLatencyMs"`
	// Link is "down" at or above this loss.
	DownLossPct float64 `json:"downLossPct"`
	// Default link costs where the protocol carries no per-link metric.
	BGPCost    float64 `json:"bgpCost"`
	StaticCost float64 `json:"staticCost"`
	// Links down for longer than this are dropped from the topology.
	ForgetAfter time.Duration `json:"-"`
	// HistorySize is the number of samples kept per node and per link.
	HistorySize int `json:"historySize"`
	// MaxEvents is the size of the event ring.
	MaxEvents int `json:"maxEvents"`
}

func DefaultConfig() Config {
	return Config{
		DegradedLatencyMs: 50, DegradedLossPct: 2, DownLossPct: 50, DegradedE2ELatencyMs: 150,
		BGPCost: 10, StaticCost: 10, ForgetAfter: 10 * time.Minute, HistorySize: 300, MaxEvents: 1000,
	}
}

// RegistryEntry is static configuration about a node: its router ID (so the
// agent can name routers it learns about) and its map position.
type RegistryEntry struct {
	RouterID  string  `json:"routerId"`
	Loopback6 string  `json:"loopback6,omitempty"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
}

// Registry maps node name to its entry.
type Registry map[string]RegistryEntry

// Link states.
const (
	StateUp       = "up"
	StateDegraded = "degraded"
	StateDown     = "down"
)

// Node statuses. Remote nodes are judged from this node's probes and routes.
const (
	StatusHealthy  = "healthy"
	StatusDegraded = "degraded"
	StatusDown     = "down"
	StatusUnknown  = "unknown"
)

// How a link is known.
const (
	SeenLocal = "local" // one end is this node: measured directly
	SeenLSDB  = "lsdb"  // advertised in the OSPF link-state database
	SeenRoute = "route" // inferred from this node's routing table
)

// NodeView is a router as served by the API.
type NodeView struct {
	ID       string          `json:"id"`
	RouterID string          `json:"routerId"`
	Self     bool            `json:"self"`
	Sources  []string        `json:"sources"` // how this node learned about it
	Position *model.Position `json:"position,omitempty"`
	Health   float64         `json:"health"` // 0-100
	Status   string          `json:"status"`
	Reasons  []string        `json:"reasons,omitempty"`
	Route    *RouteInfo      `json:"route,omitempty"`  // this node's route to its router ID
	Route6   *RouteInfo      `json:"route6,omitempty"` // and to its IPv6 loopback

	// Self only.
	Daemons       []string  `json:"daemons,omitempty"`
	LastSeen      time.Time `json:"lastSeen"`
	RouteCount    int       `json:"routeCount,omitempty"`
	NeighborCount int       `json:"neighborCount,omitempty"`
	NeighborsUp   int       `json:"neighborsUp,omitempty"`

	// Probe results: link probes for self, end-to-end probe for others.
	ProbeLatency *float64 `json:"probeLatencyMs,omitempty"`
	ProbeOneWay  *float64 `json:"probeOneWayMs,omitempty"`
	ProbeLoss    *float64 `json:"probeLossPct,omitempty"`
	// End-to-end probe to the IPv6 loopback (others only).
	ProbeLatency6 *float64 `json:"probeLatency6Ms,omitempty"`
	ProbeLoss6    *float64 `json:"probeLoss6Pct,omitempty"`
	// Clock (self only): "synced" when one-way delays are trustworthy,
	// "unsynced" when probes saw clock disagreement, empty when unknown.
	Clock string `json:"clock,omitempty"`
}

// RouteInfo summarizes this node's selected route toward a router ID.
type RouteInfo struct {
	Prefix   string   `json:"prefix"`
	Protocol string   `json:"protocol"`
	NextHops []string `json:"nextHops,omitempty"` // several for ECMP
	Vias     []string `json:"vias,omitempty"`     // next-hop node names
	Metric   int      `json:"metric"`
}

// LinkView is a directed link as served by the API.
type LinkView struct {
	ID            string    `json:"id"` // "src>dst:protocol"
	Source        string    `json:"source"`
	Target        string    `json:"target"`
	Protocol      string    `json:"protocol"`
	Seen          string    `json:"seen"` // local | lsdb | route
	State         string    `json:"state"`
	Reason        string    `json:"reason,omitempty"`
	Cost          float64   `json:"cost"`
	LatencyMs     *float64  `json:"latencyMs,omitempty"` // round trip
	OneWayMs      *float64  `json:"oneWayMs,omitempty"`  // Source -> Target, when clocks are synced
	JitterMs      *float64  `json:"jitterMs,omitempty"`
	LossPct       *float64  `json:"lossPct,omitempty"` // Source -> Target when measurable, else round trip
	ThroughputBps float64   `json:"throughputBps"`     // bits per second Source -> Target (local links only)
	BFD           string    `json:"bfd,omitempty"`     // BFD session state, when BFD watches this link
	Note          string    `json:"note,omitempty"`    // e.g. "standby: floating static"
	Interface     string    `json:"interface,omitempty"`
	PeerAddress   string    `json:"peerAddress,omitempty"`
	UptimeSec     float64   `json:"uptimeSec,omitempty"`
	Flaps         int       `json:"flaps"`
	LastChange    time.Time `json:"lastChange"`
}

// Topology is the full graph view from this node.
type Topology struct {
	Self        string     `json:"self"`
	GeneratedAt time.Time  `json:"generatedAt"`
	Nodes       []NodeView `json:"nodes"`
	Links       []LinkView `json:"links"`
	Config      Config     `json:"config"`
	// LastConvergenceMs is the most recent measured route convergence time.
	LastConvergenceMs *float64 `json:"lastConvergenceMs,omitempty"`
	// ConvergenceTiming is "kernel" (netlink timestamps, ms precision) or
	// "poll" (snapshot diffs, precision = polling interval).
	ConvergenceTiming string `json:"convergenceTiming,omitempty"`
	// OpenIncidents counts incidents not yet resolved.
	OpenIncidents int `json:"openIncidents"`
}

// Event is one entry in the event log.
type Event struct {
	ID       int64     `json:"id"`
	Time     time.Time `json:"time"`
	Subject  string    `json:"subject"` // node name or link id
	Kind     string    `json:"kind"`    // "node" | "link"
	Type     string    `json:"type"`
	Severity string    `json:"severity"`
	Details  string    `json:"details"`
}

// ReachRow is this node's reachability toward one router.
type ReachRow struct {
	Node      string     `json:"node"`
	RouterID  string     `json:"routerId"`
	Reachable bool       `json:"reachable"`
	Route     *RouteInfo `json:"route,omitempty"`
	Graph     bool       `json:"graph"`  // a path exists over non-down links in this node's view
	Probed    *bool      `json:"probed"` // end-to-end probe got replies (nil = not probed)
	LatencyMs *float64   `json:"latencyMs,omitempty"`
	OneWayMs  *float64   `json:"oneWayMs,omitempty"`
	LossPct   *float64   `json:"lossPct,omitempty"`
	FwdLoss   *float64   `json:"forwardLossPct,omitempty"`
	RevLoss   *float64   `json:"reverseLossPct,omitempty"`
	// IPv6, toward the router's IPv6 loopback.
	Route6     *RouteInfo `json:"route6,omitempty"`
	Reachable6 *bool      `json:"reachable6,omitempty"`
	Latency6Ms *float64   `json:"latency6Ms,omitempty"`
	Loss6Pct   *float64   `json:"loss6Pct,omitempty"`
}

// Reachability lists this node's reachability toward every known router.
type Reachability struct {
	Self string     `json:"self"`
	Rows []ReachRow `json:"rows"`
}

// LinkSample is one history point for a link.
type LinkSample struct {
	Time          time.Time `json:"t"`
	State         string    `json:"state"`
	LatencyMs     *float64  `json:"latencyMs,omitempty"`
	OneWayMs      *float64  `json:"oneWayMs,omitempty"`
	JitterMs      *float64  `json:"jitterMs,omitempty"`
	LossPct       *float64  `json:"lossPct,omitempty"`
	ThroughputBps float64   `json:"throughputBps"`
}

// NodeSample is one history point for a node.
type NodeSample struct {
	Time       time.Time `json:"t"`
	Health     float64   `json:"health"`
	RouteCount int       `json:"routeCount"`
	LatencyMs  *float64  `json:"latencyMs,omitempty"`
}

// NodeDetail is the node detail panel payload. Snapshot is only set for self.
type NodeDetail struct {
	Node     NodeView        `json:"node"`
	Snapshot *model.Snapshot `json:"snapshot,omitempty"`
	Links    []LinkView      `json:"links"`
	Events   []Event         `json:"events"`
}
