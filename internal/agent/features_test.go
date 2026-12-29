package agent

import (
	"encoding/json"
	"frr-control-plane/internal/model"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func f(v float64) *float64 { return &v }

func labSnapshotA(t time.Time) model.Snapshot {
	return model.Snapshot{
		Node: "frr-control-plane", Timestamp: t, RouterID: "10.255.0.1",
		Daemons: []string{"bfdd", "mgmtd", "ospf6d", "ospfd", "staticd", "zebra"},
		Interfaces: []model.Interface{
			{Name: "eth1", Up: true, Addresses: []string{"10.10.12.1/24", "fd00:10:12::1/64"}, OSPFCost: 10},
			{Name: "eth2", Up: true, Addresses: []string{"10.10.14.1/24", "fd00:10:14::1/64"}, OSPFCost: 10},
			{Name: "eth3", Up: true, Addresses: []string{"10.10.13.1/24", "fd00:10:13::1/64"}},
			{Name: "lo", Up: true, Addresses: []string{"127.0.0.1/8", "10.255.0.1/32", "fd00:255::1/128"}},
		},
		Routes: []model.Route{
			{Prefix: "10.255.0.3/32", Protocol: "ospf", Selected: true, Distance: 110, Metric: 20, NextHop: "10.10.12.2",
				NextHops: []model.NextHop{{IP: "10.10.12.2", Interface: "eth1", Active: true}, {IP: "10.10.14.4", Interface: "eth2", Active: true}}},
			{Prefix: "10.255.0.3/32", Protocol: "static", Distance: 200, NextHop: "10.10.13.3",
				NextHops: []model.NextHop{{IP: "10.10.13.3", Interface: "eth3", Active: true}}},
			{Prefix: "fd00:255::3/128", Protocol: "ospf6", Selected: true, Metric: 20,
				NextHops: []model.NextHop{{IP: "fe80::b", Interface: "eth1", Active: true}, {IP: "fe80::d", Interface: "eth2", Active: true}}},
			{Prefix: "fd00:255::2/128", Protocol: "ospf6", Selected: true, Metric: 10,
				NextHops: []model.NextHop{{IP: "fe80::b", Interface: "eth1", Active: true}}},
			{Prefix: "10.255.0.2/32", Protocol: "ospf", Selected: true, Metric: 10,
				NextHops: []model.NextHop{{IP: "10.10.12.2", Interface: "eth1", Active: true}}},
		},
		OSPFNeighbors: []model.OSPFNeighbor{
			{RouterID: "10.255.0.2", State: "Full/DR", Address: "10.10.12.2", Interface: "eth1"},
			{RouterID: "10.255.0.4", State: "Full/DR", Address: "10.10.14.4", Interface: "eth2"},
		},
		OSPF6Neighbors: []model.OSPF6Neighbor{{RouterID: "10.255.0.2", State: "Full", Interface: "eth1"}},
		OSPF6Prefixes:  []model.OSPF6Prefix{{Router: "10.255.0.2", Prefix: "fd00:255::2/128"}, {Router: "10.255.0.4", Prefix: "fd00:255::4/128"}},
		BFDPeers: []model.BFDPeer{
			{Peer: "10.10.12.2", Interface: "eth1", Status: "up", RxMs: 100, TxMs: 100, Multiplier: 3, RemoteTxMs: 150, RemoteMultiplier: 4},
			{Peer: "10.10.14.4", Interface: "eth2", Status: "down"},
		},
		Probes: []model.Probe{
			{Address: "10.10.12.2", Kind: "link", Sent: 5, Received: 4, LossPct: 20, LatencyMs: 0.4, ForwardMs: f(0.2),
				ForwardLossPct: f(0), ReverseLossPct: f(20), Clock: "synced"},
			{Address: "10.10.14.4", Kind: "link", Sent: 5, Received: 5, LatencyMs: 0.4, ForwardMs: f(0.2),
				ForwardLossPct: f(0), ReverseLossPct: f(0), Clock: "synced"},
			{Address: "10.10.13.3", Kind: "link", Sent: 5, Received: 5, LatencyMs: 0.3, Clock: "unsynced"},
			{Address: "10.255.0.3", Kind: "e2e", Sent: 5, Received: 5, LatencyMs: 0.6, ForwardMs: f(0.3), Clock: "synced"},
			{Address: "fd00:255::2", Kind: "e2e", Sent: 5, Received: 5, LatencyMs: 0.7, Clock: "synced"},
		},
	}
}

func TestLabFeatures(t *testing.T) {
	s := NewStore(DefaultConfig(), "frr-control-plane")
	s.Ingest(labSnapshotA(time.Now()))
	topo := s.Topology()

	c := nodeByID(topo, "10.255.0.3")
	if c.Route == nil || strings.Join(c.Route.Vias, ",") != "10.255.0.2,10.255.0.4" {
		t.Fatalf("C = %+v / %+v", c, c.Route)
	}
	for _, id := range []string{"10.255.0.2>10.255.0.3:route", "10.255.0.4>10.255.0.3:route"} {
		if l := linkByID(topo, id); l == nil || l.Seen != SeenRoute {
			t.Fatalf("missing inferred ECMP hop %s", id)
		}
	}

	st := linkByID(topo, "frr-control-plane>10.255.0.3:static")
	if st == nil || st.State != StateUp || !strings.HasPrefix(st.Note, "standby") {
		t.Fatalf("standby static = %+v", st)
	}
	if p, _ := s.ShortestPath("frr-control-plane", "10.255.0.3", "cost"); len(p.Nodes) != 3 {
		t.Fatalf("path should avoid the standby static: %+v", p)
	}

	if l := linkByID(topo, "frr-control-plane>10.255.0.4:ospf"); l.State != StateDown || l.Reason != "BFD down" || l.BFD == nil || l.BFD.Status != "down" {
		t.Fatalf("BFD link = %+v", l)
	}

	out, in := linkByID(topo, "frr-control-plane>10.255.0.2:ospf"), linkByID(topo, "10.255.0.2>frr-control-plane:ospf")
	if out.State != StateUp || *out.LossPct != 0 || in.State != StateDegraded || *in.LossPct != 20 || out.BFD == nil || out.BFD.Status != "up" || out.BFD.DetectMs != 600 {
		t.Fatalf("directional loss out=%+v in=%+v", out, in)
	}

	if l := linkByID(topo, "frr-control-plane>10.255.0.2:ospf6"); l == nil || l.LatencyMs == nil {
		t.Fatalf("ospf6 link = %+v", l)
	}

	if self := topo.Nodes[0]; !self.Self || self.Clock != "unsynced" {
		t.Fatalf("self clock = %+v", self)
	}

	var has6 bool
	for _, pt := range s.ProbeTargets() {
		has6 = has6 || pt.Address == "fd00:255::2"
	}
	if !has6 {
		t.Fatalf("targets = %+v", s.ProbeTargets())
	}
	for _, r := range s.Reachability().Rows {
		if r.Node == "10.255.0.2" && (r.Reachable6 == nil || !*r.Reachable6 || r.Route6 == nil) {
			t.Fatalf("reach C = %+v", r)
		}
	}
}

func TestKernelTimedConvergence(t *testing.T) {
	s := NewStore(DefaultConfig(), "frr-control-plane")
	t0 := time.Now()
	s.Ingest(labSnapshotA(t0))

	s.Kernel("route-add", "eth1", "10.10.12.0/24", t0.Add(-3*time.Second))
	s.Kernel("link-down", "eth3", "", t0.Add(100*time.Millisecond))
	s.Kernel("route-del", "eth3", "10.10.13.0/24", t0.Add(101*time.Millisecond))
	s.Kernel("route-add", "eth1", "10.255.0.3/32", t0.Add(550*time.Millisecond))
	s.now = func() time.Time { return t0.Add(12 * time.Second) }
	s.Ingest(labSnapshotA(t0.Add(12 * time.Second)))
	topo := s.Topology()
	if topo.ConvergenceTiming != "kernel" || topo.LastConvergenceMs == nil || *topo.LastConvergenceMs != 450 {
		t.Fatalf("convergence = %v %v", topo.ConvergenceTiming, topo.LastConvergenceMs)
	}
}

func TestHistoryPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	h, err := OpenHistory(path, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s := NewStore(DefaultConfig(), "frr-control-plane")
	if err := s.UseHistory(h); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := range 3 {
		s.Ingest(labSnapshotA(now.Add(time.Duration(i) * 2 * time.Second)))
	}
	if got := s.LinkHistory("frr-control-plane>10.255.0.2:ospf", time.Hour); len(got) == 0 || got[0].LatencyMs == nil {
		t.Fatalf("link history = %+v", got)
	}
	if got := s.NodeHistory("10.255.0.3", time.Hour); len(got) == 0 {
		t.Fatal("no node history")
	}
	n := len(s.Events(1000, ""))
	_ = h.Close()

	h2, err := OpenHistory(path, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h2.Close() }()
	s2 := NewStore(DefaultConfig(), "frr-control-plane")
	if err := s2.UseHistory(h2); err != nil {
		t.Fatal(err)
	}
	if got := len(s2.Events(1000, "")); got != n || n == 0 {
		t.Fatalf("events after restart = %d, want %d", got, n)
	}
}

func TestAlertWebhook(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Error(err)
		}
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
	}))
	defer srv.Close()

	s := NewStore(DefaultConfig(), "frr-control-plane")
	s.UseAlerter(NewAlerter("frr-control-plane", AlertRules{MinSeverity: "warning"}, NewWebhook(srv.URL)))
	s.Ingest(labSnapshotA(time.Now()))
	snap := labSnapshotA(time.Now())
	snap.BFDPeers[0].Status = "down"
	s.Ingest(snap)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	var texts []string
	for _, m := range got {
		texts = append(texts, m["text"].(string))
	}
	all := strings.Join(texts, "\n")
	if !strings.Contains(all, "BFD 10.10.12.2") || !strings.Contains(all, "frr-control-plane>10.255.0.2:ospf") {
		t.Fatalf("alerts = %q", all)
	}
	if strings.Contains(all, "route-") {
		t.Fatalf("route churn should not alert: %q", all)
	}
}

func TestConvergenceWindowsDoNotMerge(t *testing.T) {
	s := NewStore(DefaultConfig(), "frr-control-plane")
	t0 := time.Now()
	s.Ingest(labSnapshotA(t0))

	s.Kernel("route-add", "eth1", "10.255.0.2/32", t0)
	s.Kernel("route-add", "eth1", "10.255.0.3/32", t0.Add(800*time.Millisecond))
	s.Kernel("route-del", "eth2", "10.255.0.4/32", t0.Add(5800*time.Millisecond))
	s.Kernel("route-add", "eth1", "10.255.0.4/32", t0.Add(5830*time.Millisecond))
	s.now = func() time.Time { return t0.Add(20 * time.Second) }
	s.Ingest(labSnapshotA(t0.Add(20 * time.Second)))
	var got []string
	for _, e := range s.Events(100, "frr-control-plane") {
		if e.Type == "convergence" {
			got = append(got, e.Details)
		}
	}
	if len(got) != 2 || !strings.Contains(got[0], "30.0 ms") || !strings.Contains(got[1], "800.0 ms") {
		t.Fatalf("convergence events = %q", got)
	}
}

func TestECMPReorderIsNotARouteChange(t *testing.T) {
	s := NewStore(DefaultConfig(), "frr-control-plane")
	s.Ingest(labSnapshotA(time.Now()))
	snap := labSnapshotA(time.Now())
	nh := snap.Routes[0].NextHops
	nh[0], nh[1] = nh[1], nh[0]
	snap.Routes[0].NextHop = nh[0].IP
	s.Ingest(snap)
	for _, e := range s.Events(100, "frr-control-plane") {
		if e.Type == "route-changed" {
			t.Fatalf("spurious event: %s", e.Details)
		}
	}
}
