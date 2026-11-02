package agent

import (
	"time"
)

type Config struct {
	DegradedLatencyMs float64 `json:"degradedLatencyMs"`
	DegradedLossPct   float64 `json:"degradedLossPct"`

	DegradedE2ELatencyMs float64 `json:"degradedE2eLatencyMs"`

	DownLossPct float64 `json:"downLossPct"`

	BGPPrefixDropPct float64 `json:"bgpPrefixDropPct"`
	BGPCost          float64 `json:"bgpCost"`
	StaticCost       float64 `json:"staticCost"`

	ForgetAfter time.Duration `json:"-"`

	HistorySize int `json:"historySize"`

	MaxEvents int `json:"maxEvents"`
}

func DefaultConfig() Config {
	return Config{
		DegradedLatencyMs: 50, DegradedLossPct: 2, DownLossPct: 50, DegradedE2ELatencyMs: 150,
		BGPPrefixDropPct: 20, BGPCost: 10, StaticCost: 10, ForgetAfter: 10 * time.Minute, HistorySize: 300, MaxEvents: 1000,
	}
}
