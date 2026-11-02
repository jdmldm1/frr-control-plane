package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"frr-control-plane/internal/agent"
	"frr-control-plane/internal/collector"
	"frr-control-plane/internal/model"
)

const traceMaxHops = 12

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

func main() {
	o, cfg := parseFlags()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	frr := &collector.Collector{
		Node: o.node, Runner: collector.NewVtyshRunner(o.vtysh, o.vtySocket), Interval: o.interval, SysfsRoot: o.sysfs, SlowEvery: o.slowEvery,
		Prober: collector.Prober{Port: o.echoPort, Count: 5, Spacing: 20 * time.Millisecond, Timeout: time.Second, NoOneWay: !o.oneWay},
	}
	if o.once {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(frr.Collect(ctx, nil))
		return
	}

	if o.simulate && !agent.IsSimNode(o.node) {
		o.node = "frr-chi"
	}
	store := agent.NewStore(cfg, o.node)
	if o.historyDB != "" {
		defer useHistory(store, o)()
	}
	if alerter := o.alerts.build(o.node); alerter != nil {
		store.UseAlerter(alerter)
	}

	if o.peers != "" {
		fleet := agent.NewFleet(strings.Split(o.peers, ","), o.peerToken)
		store.UseFleet(fleet)
		go fleet.Run(ctx)
	}

	mux := http.NewServeMux()
	mux.Handle("/", tokens{admin: o.authToken, read: o.readToken}.middleware(agent.Handler(store, staticFiles(o.static))))
	if o.simulate {
		simulate(ctx, store, mux, o)
	} else {
		monitor(ctx, store, frr, o)
	}
	serve(ctx, mux, o.addr)
}

func useHistory(store *agent.Store, o options) (closeDB func()) {
	db, err := agent.OpenHistory(o.historyDB, o.retention)
	if err != nil {
		log.Fatalf("history: %v", err)
	}
	db.ReplayRetention = o.replayRetention
	if err := store.UseHistory(db); err != nil {
		log.Fatalf("history: %v", err)
	}
	return func() { db.Close() }
}

func simulate(ctx context.Context, store *agent.Store, mux *http.ServeMux, o options) {
	sim, err := agent.NewSimulator(store, o.interval, o.node)
	if err != nil {
		log.Fatal(err)
	}
	store.UseTracer(sim.Trace)
	mux.HandleFunc("POST /api/v1/sim/fault", sim.HandleFault)
	go sim.Run(ctx, o.chaos)
	log.Printf("simulating the mesh as seen from %s (chaos=%v)", o.node, o.chaos)
}

func monitor(ctx context.Context, store *agent.Store, frr *collector.Collector, o options) {
	go func() {
		err := collector.WatchKernel(ctx, func(e collector.KernelEvent) { store.Kernel(e.Kind, e.Interface, e.Prefix, e.Time) })
		if err != nil {
			log.Printf("kernel route watch unavailable (%v); convergence is timed by polling", err)
		}
	}()
	go func() {
		if err := collector.ServeEcho(ctx, o.echoPort); err != nil {
			log.Fatalf("echo responder: %v", err)
		}
	}()
	go func() {
		tick := time.NewTicker(o.interval)
		defer tick.Stop()
		for {
			store.Ingest(frr.Collect(ctx, store.ProbeTargets()))
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	store.UseTracer(func(ctx context.Context, dst string, flows int) ([]model.TraceFlow, error) {
		return collector.Trace(ctx, selfRouterID(store), dst, o.echoPort, flows, traceMaxHops)
	})
	log.Printf("monitoring the local FRR every %s", o.interval)
}

func selfRouterID(store *agent.Store) string {
	for _, n := range store.Topology().Nodes {
		if n.Self {
			return n.RouterID
		}
	}
	return ""
}

func serve(ctx context.Context, handler http.Handler, addr string) {
	srv := &http.Server{Addr: addr, Handler: handler}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	log.Printf("dashboard on %s", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func staticFiles(dir string) fs.FS {
	if dir == "" {
		return nil
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		log.Printf("dashboard dir %q not found; serving the API only", dir)
		return nil
	}
	return os.DirFS(dir)
}
