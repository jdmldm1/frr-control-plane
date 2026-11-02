package main

import (
	"context"
	"encoding/json"
	"errors"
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
