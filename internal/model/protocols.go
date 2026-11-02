package model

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
