package model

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
