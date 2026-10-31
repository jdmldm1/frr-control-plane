// Command agent is the per-node FRR monitor. It polls the local FRR instance
// via vtysh, runs active probes, builds this node's view of the network and
// serves it, with the dashboard, on this node only. Nothing is sent to or
// fetched from other nodes except probe packets.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"frr-metrics/internal/agent"
	"frr-metrics/internal/collector"
	"frr-metrics/internal/model"
)

func main() {
	hostname, _ := os.Hostname()
	cfg := agent.DefaultConfig()
	var (
		node       = flag.String("node", env("NODE_NAME", hostname), "this node's name")
		addr       = flag.String("addr", env("LISTEN_ADDR", ":8080"), "dashboard/API listen address")
		static     = flag.String("static", env("DASHBOARD_DIR", "dashboard/dist"), "dashboard build directory; empty disables")
		registry   = flag.String("registry", env("REGISTRY_FILE", ""), "JSON file: node name -> {routerId, lat, lng}")
		interval   = flag.Duration("interval", envDuration("INTERVAL", 2*time.Second), "polling interval (1s-5s recommended)")
		vtysh      = flag.String("vtysh", env("VTYSH", "vtysh"), "path to vtysh")
		echoPort   = flag.Int("echo-port", envInt("ECHO_PORT", 7946), "UDP port for the probe echo responder")
		sysfs      = flag.String("sysfs", env("SYSFS_NET", "/sys/class/net"), "sysfs net dir for counter fallback; empty disables")
		once       = flag.Bool("once", false, "collect one snapshot, print it as JSON and exit")
		simulate   = flag.Bool("simulate", false, "simulate a 5-router mesh and monitor it as -node (default frr-chi)")
		chaos      = flag.Bool("chaos", true, "with -simulate, inject random faults")
		histDB     = flag.String("history-db", env("HISTORY_DB", ""), "SQLite file for persistent history and events; empty keeps history in memory")
		retain     = flag.Duration("retention", envDuration("RETENTION", 7*24*time.Hour), "how long to keep history in the database")
		webhook    = flag.String("alert-webhook", env("ALERT_WEBHOOK", ""), "POST alerts here (Slack-compatible JSON); empty disables")
		alertSev   = flag.String("alert-min-severity", env("ALERT_MIN_SEVERITY", "warning"), "lowest severity to alert on: info, warning, error")
		slowN      = flag.Int("slow-every", envInt("SLOW_EVERY", 5), "refresh OSPF database, BGP table and neighbor identities every N polls")
		oneWay     = flag.Bool("one-way", env("ONE_WAY", "true") == "true", "measure one-way delay (needs synchronized clocks; auto-hidden when they disagree)")
		replayKeep = flag.Duration("replay-retention", envDuration("REPLAY_RETENTION", 6*time.Hour), "how long to keep topology frames for replay (about 5 KB each per poll)")
		simMove    = flag.Bool("sim-move", false, "with -simulate, fly frr-den around the western US; delays follow distance")
		simSpeed   = flag.Float64("sim-speed", 20000, "with -sim-move, speed in km/h")
	)
	flag.Float64Var(&cfg.DegradedLatencyMs, "degraded-latency-ms", cfg.DegradedLatencyMs, "link degraded above this RTT (or one-way x2)")
	flag.Float64Var(&cfg.DegradedLossPct, "degraded-loss-pct", cfg.DegradedLossPct, "link degraded above this probe loss")
	flag.Float64Var(&cfg.DegradedE2ELatencyMs, "degraded-e2e-latency-ms", cfg.DegradedE2ELatencyMs, "remote node degraded above this end-to-end RTT")
	flag.Float64Var(&cfg.DownLossPct, "down-loss-pct", cfg.DownLossPct, "link down at or above this probe loss")
	flag.Float64Var(&cfg.BGPCost, "bgp-cost", cfg.BGPCost, "path cost of a BGP link")
	flag.Float64Var(&cfg.StaticCost, "static-cost", cfg.StaticCost, "path cost of a static link")
	flag.IntVar(&cfg.HistorySize, "history", cfg.HistorySize, "samples of history kept per node and link")
	flag.DurationVar(&cfg.ForgetAfter, "forget-after", cfg.ForgetAfter, "drop links that have been down this long")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	c := &collector.Collector{
		Node: *node, Runner: collector.VtyshRunner{Path: *vtysh}, Interval: *interval, SysfsRoot: *sysfs,
		Prober:    collector.Prober{Port: *echoPort, Count: 5, Spacing: 20 * time.Millisecond, Timeout: time.Second, NoOneWay: !*oneWay},
		SlowEvery: *slowN,
	}
	if *once {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(c.Collect(ctx, nil))
		return
	}

	reg := loadRegistry(*registry)
	if *simulate {
		if reg == nil {
			reg = agent.SimNodes()
		}
		if _, ok := reg[*node]; !ok {
			*node = "frr-chi"
		}
	}
	if e, ok := reg[*node]; ok {
		c.Position = &model.Position{Lat: e.Lat, Lng: e.Lng}
	}
	store := agent.NewStore(cfg, *node, reg)
	if *histDB != "" {
		h, err := agent.OpenHistory(*histDB, *retain)
		if err != nil {
			log.Fatalf("history: %v", err)
		}
		h.ReplayRetention = *replayKeep
		defer h.Close()
		if err := store.UseHistory(h); err != nil {
			log.Fatalf("history: %v", err)
		}
		log.Printf("history in %s (retention %s)", *histDB, *retain)
	}
	if *webhook != "" {
		store.UseAlerter(agent.NewAlerter(*webhook, *alertSev, *node))
		log.Printf("alerting %s and above to webhook", *alertSev)
	}

	mux := http.NewServeMux()
	mux.Handle("/", agent.Handler(store, staticFS(*static)))

	if *simulate {
		sim, err := agent.NewSimulator(store, *interval, *node)
		if err != nil {
			log.Fatal(err)
		}
		store.UseTracer(sim.Trace)
		if *simMove {
			west := []model.Position{{Lat: 40.76, Lng: -111.89}, {Lat: 47.61, Lng: -122.33}, {Lat: 37.77, Lng: -122.42}, {Lat: 34.05, Lng: -118.24}}
			if err := sim.Move("frr-den", west, *simSpeed, 3000); err != nil {
				log.Fatal(err)
			}
		}
		go sim.Run(ctx, *chaos)
		mux.HandleFunc("POST /api/v1/sim/fault", sim.HandleFault)
		log.Printf("simulating the mesh as seen from %s (chaos=%v)", *node, *chaos)
	} else {
		go func() {
			err := collector.WatchKernel(ctx, func(e collector.KernelEvent) {
				store.Kernel(e.Kind, e.Interface, e.Prefix, e.Time)
			})
			if err != nil {
				log.Printf("kernel route watch unavailable (%v); convergence is timed by polling", err)
			}
		}()
		go func() {
			if err := collector.ServeEcho(ctx, *echoPort); err != nil {
				log.Fatalf("echo responder: %v", err)
			}
		}()
		go func() {
			t := time.NewTicker(*interval)
			defer t.Stop()
			for {
				store.Ingest(c.Collect(ctx, store.ProbeTargets()))
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
		// Traceroute from this node's router ID (Linux raw sockets).
		store.UseTracer(func(ctx context.Context, dst string, flows int) ([]model.TraceFlow, error) {
			src := ""
			for _, n := range store.Topology().Nodes {
				if n.Self {
					src = n.RouterID
				}
			}
			return collector.Trace(ctx, src, dst, *echoPort, flows, 12)
		})
		log.Printf("monitoring local FRR on %s every %s", *node, *interval)
	}

	srv := &http.Server{Addr: *addr, Handler: mux}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	log.Printf("dashboard on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func staticFS(dir string) fs.FS {
	if dir == "" {
		return nil
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		log.Printf("dashboard dir %q not found; serving API only", dir)
		return nil
	}
	return os.DirFS(dir)
}

func loadRegistry(path string) agent.Registry {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("registry: %v", err)
	}
	var r agent.Registry
	if err := json.Unmarshal(b, &r); err != nil {
		log.Fatalf("registry: %v", err)
	}
	return r
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}

func envDuration(k string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(k)); err == nil {
		return v
	}
	return def
}
