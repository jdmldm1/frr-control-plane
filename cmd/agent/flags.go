package main

import (
	"flag"
	"os"
	"strconv"
	"time"

	"frr-control-plane/internal/agent"
)

type options struct {
	node, addr, static, vtysh, vtySocket, authToken, readToken, peers, peerToken, sysfs, historyDB string
	alerts                                                                                         alertOptions
	interval, retention, replayRetention                                                           time.Duration
	echoPort, slowEvery                                                                            int
	once, simulate, chaos, oneWay                                                                  bool
}

func parseFlags() (options, agent.Config) {
	hostname, _ := os.Hostname()
	cfg := agent.DefaultConfig()
	var o options
	flag.StringVar(&o.node, "node", env("NODE_NAME", hostname), "fallback name until FRR reports its hostname")
	flag.StringVar(&o.addr, "addr", env("LISTEN_ADDR", ":8080"), "dashboard and API listen address")
	flag.StringVar(&o.static, "static", env("DASHBOARD_DIR", "dashboard/dist"), "dashboard build directory; empty serves the API only")
	flag.StringVar(&o.vtysh, "vtysh", env("VTYSH", "vtysh"), "vtysh command, or a wrapper such as \"docker exec frr vtysh\" or \"kubectl exec -n frr pod/frr -c frr -- vtysh\"")
	flag.StringVar(&o.vtySocket, "vty-socket", env("VTY_SOCKET", ""), "directory holding FRR vty sockets (shared volume); empty uses vtysh default")
	flag.StringVar(&o.authToken, "auth-token", env("AUTH_TOKEN", ""), "admin bearer token (or ?token=) required on every API request; empty disables auth")
	flag.StringVar(&o.readToken, "read-token", env("READ_TOKEN", ""), "token that may only read; needs -auth-token")
	flag.StringVar(&o.sysfs, "sysfs", env("SYSFS_NET", "/sys/class/net"), "sysfs net directory for interface counters; empty disables")
	flag.StringVar(&o.historyDB, "history-db", env("HISTORY_DB", ""), "SQLite file for persistent history; empty keeps it in memory")
	flag.StringVar(&o.peers, "peers", env("PEERS", ""), "comma-separated URLs of other nodes' dashboards, listed on the fleet page")
	flag.StringVar(&o.peerToken, "peer-token", env("PEER_TOKEN", ""), "bearer token for reading the peers")
	o.alerts.register()
	flag.DurationVar(&o.interval, "interval", envDuration("INTERVAL", 2*time.Second), "polling interval")
	flag.DurationVar(&o.retention, "retention", envDuration("RETENTION", 7*24*time.Hour), "how long history is kept")
	flag.DurationVar(&o.replayRetention, "replay-retention", envDuration("REPLAY_RETENTION", 6*time.Hour), "how long replay frames are kept")
	flag.IntVar(&o.echoPort, "echo-port", envInt("ECHO_PORT", 7946), "UDP port of the probe echo responder")
	flag.IntVar(&o.slowEvery, "slow-every", envInt("SLOW_EVERY", 5), "refresh the OSPF database and BGP tables every N polls")
	flag.BoolVar(&o.oneWay, "one-way", env("ONE_WAY", "true") == "true", "measure one-way delay when clocks agree")
	flag.BoolVar(&o.once, "once", false, "print one snapshot as JSON and exit")
	flag.BoolVar(&o.simulate, "simulate", false, "simulate a 5-router mesh instead of reading FRR")
	flag.BoolVar(&o.chaos, "chaos", true, "with -simulate, inject random faults")

	flag.Float64Var(&cfg.DegradedLatencyMs, "degraded-latency-ms", cfg.DegradedLatencyMs, "link degraded above this RTT (or twice the one-way delay)")
	flag.Float64Var(&cfg.DegradedLossPct, "degraded-loss-pct", cfg.DegradedLossPct, "link degraded above this probe loss")
	flag.Float64Var(&cfg.DegradedE2ELatencyMs, "degraded-e2e-latency-ms", cfg.DegradedE2ELatencyMs, "remote router degraded above this end-to-end RTT")
	flag.Float64Var(&cfg.DownLossPct, "down-loss-pct", cfg.DownLossPct, "link down at or above this probe loss")
	flag.Float64Var(&cfg.BGPPrefixDropPct, "bgp-prefix-drop-pct", cfg.BGPPrefixDropPct, "raise bgp-prefix-drop when a peer loses this share of its prefixes")
	flag.Float64Var(&cfg.BGPCost, "bgp-cost", cfg.BGPCost, "path cost of a BGP link")
	flag.Float64Var(&cfg.StaticCost, "static-cost", cfg.StaticCost, "path cost of a static link")
	flag.IntVar(&cfg.HistorySize, "history", cfg.HistorySize, "in-memory samples per node and link")
	flag.DurationVar(&cfg.ForgetAfter, "forget-after", cfg.ForgetAfter, "forget links and routers gone this long")
	flag.Parse()
	return o, cfg
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return v
	}
	return fallback
}
