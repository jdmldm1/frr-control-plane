package agent

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"frr-control-plane/internal/model"
)

func isisSnapshot(probes []model.Probe) model.Snapshot {
	return model.Snapshot{
		Node: "isis1", Timestamp: time.Now(), RouterID: "10.9.0.1", Hostname: "isis1",
		Daemons: []string{"isisd", "ripd", "zebra"},
		Interfaces: []model.Interface{
			{Name: "eth0", Up: true, Addresses: []string{"172.21.0.2/16"}},
			{Name: "lo", Up: true, Addresses: []string{"10.9.0.1/32"}},
		},
		ISISNeighbors: []model.ISISNeighbor{{System: "isis2", State: "Up", Interface: "eth0", Level: 2, Address: "172.21.0.3"}},
		ISISRouters: []model.ISISRouter{
			{Hostname: "isis1", RouterID: "10.9.0.1", Neighbors: []string{"isis2"}, Metrics: []int{20}},
			{Hostname: "isis2", RouterID: "10.9.0.2", Neighbors: []string{"isis1", "isis3"}, Metrics: []int{20, 5}},
			{Hostname: "isis3", RouterID: "10.9.0.3", Neighbors: []string{"isis2"}, Metrics: []int{5}},
		},
		RIPSources: []model.RIPSource{{Address: "172.21.0.9"}},
		Probes:     probes,
	}
}

func findLink(t Topology, id string) (LinkView, bool) {
	for _, l := range t.Links {
		if l.ID == id {
			return l, true
		}
	}
	return LinkView{}, false
}

func TestISISAndRIPLinks(t *testing.T) {
	s := NewStore(DefaultConfig(), "isis1")
	s.Ingest(isisSnapshot(nil))
	topo := s.Topology()

	local, ok := findLink(topo, "isis1>isis2:isis")
	if !ok || local.Seen != SeenLocal || local.State != StateUp || local.Cost != 20 || local.Interface != "eth0" {
		t.Fatalf("local isis link = %+v ok=%v", local, ok)
	}
	remote, ok := findLink(topo, "isis2>isis3:isis")
	if !ok || remote.Seen != SeenLSDB || remote.Cost != 5 {
		t.Fatalf("lsdb isis link = %+v ok=%v", remote, ok)
	}
	if rip, ok := findLink(topo, "isis1>172.21.0.9:rip"); !ok || rip.Seen != SeenLocal || rip.State != StateUp {
		t.Fatalf("rip link = %+v ok=%v", rip, ok)
	}
	if len(topo.Nodes) != 4 {
		t.Fatalf("nodes = %d, want self + isis2 + isis3 + rip peer", len(topo.Nodes))
	}
}

func TestSilentPeerIsNotLoss(t *testing.T) {
	silent := []model.Probe{{Address: "172.21.0.3", Kind: "link", Sent: 5, LossPct: 100}}
	s := NewStore(DefaultConfig(), "isis1")
	s.Ingest(isisSnapshot(silent))
	link, _ := findLink(s.Topology(), "isis1>isis2:isis")
	if link.State != StateUp || link.LossPct != nil {
		t.Fatalf("a peer that never answered must stay unmeasured: %+v", link)
	}

	answered := []model.Probe{{Address: "172.21.0.3", Kind: "link", Sent: 5, Received: 5, LatencyMs: 1}}
	s.Ingest(isisSnapshot(answered))
	s.Ingest(isisSnapshot(silent))
	link, _ = findLink(s.Topology(), "isis1>isis2:isis")
	if link.LossPct == nil || *link.LossPct != 100 || link.State != StateDown {
		t.Fatalf("a peer that went silent after answering is loss: %+v", link)
	}
}

func TestVRFRouteLookup(t *testing.T) {
	s := NewStore(DefaultConfig(), "isis1")
	snap := isisSnapshot(nil)
	snap.Routes = []model.Route{{Prefix: "10.1.0.0/24", Protocol: "isis", Selected: true, Distance: 115}}
	snap.VRFRoutes = []model.Route{{VRF: "red", Prefix: "192.168.99.0/24", Protocol: "static", Selected: true, Distance: 1}}
	s.Ingest(snap)

	if got := s.VRFs(); len(got) != 2 || got[0] != "default" || got[1] != "red" {
		t.Fatalf("vrfs = %v", got)
	}
	if _, ok := s.RouteLookup("192.168.99.7", ""); ok {
		t.Fatal("a VRF route must not leak into the default table")
	}
	if l, ok := s.RouteLookup("192.168.99.7", "red"); !ok || l.Prefix != "192.168.99.0/24" || l.VRF != "red" {
		t.Fatalf("red lookup = %+v ok=%v", l, ok)
	}
	if p := s.RoutePrefixes("red"); len(p) != 1 || p[0].Prefix != "192.168.99.0/24" {
		t.Fatalf("red prefixes = %+v", p)
	}
}

func TestRoutedRouterWithoutAgentIsUnknownNotDown(t *testing.T) {
	s := NewStore(DefaultConfig(), "isis1")
	snap := isisSnapshot([]model.Probe{{Address: "10.9.0.2", Kind: "e2e", Sent: 5, LossPct: 100}})
	snap.Routes = []model.Route{{Prefix: "10.9.0.2/32", Protocol: "isis", Selected: true, NextHop: "172.21.0.3", Interface: "eth0",
		NextHops: []model.NextHop{{IP: "172.21.0.3", Interface: "eth0", Active: true}}}}
	s.Ingest(snap)
	for _, n := range s.Topology().Nodes {
		if n.ID == "isis2" && n.Status != StatusUnknown {
			t.Fatalf("isis2 = %s %v, want unknown", n.Status, n.Reasons)
		}
	}
}

func TestTableSessionsBecomeLinksAndEvents(t *testing.T) {
	ldp := model.Table{Protocol: "LDP", Title: "Neighbors",
		Columns: []string{"neighborId", "state", "transportAddress"},
		Rows:    [][]string{{"10.8.0.2", "OPERATIONAL", "172.21.0.12"}},
		Session: &model.SessionShape{State: "state", Up: []string{"OPERATIONAL"}, Peer: "transportAddress", RouterID: "neighborId"}}
	s := NewStore(DefaultConfig(), "isis1")
	snap := isisSnapshot(nil)
	snap.Tables = []model.Table{ldp}
	s.Ingest(snap)

	link, ok := findLink(s.Topology(), "isis1>10.8.0.2:ldp")
	if !ok || link.Seen != SeenLocal || link.State != StateUp {
		t.Fatalf("ldp link = %+v ok=%v", link, ok)
	}

	down := isisSnapshot(nil)
	ldp.Rows = [][]string{{"10.8.0.2", "NON EXISTENT", "172.21.0.12"}}
	down.Tables = []model.Table{ldp}
	down.Timestamp = snap.Timestamp.Add(2 * time.Second)
	s.Ingest(down)
	found := false
	for _, e := range s.Events(50, "") {
		found = found || strings.Contains(e.Details, "LDP") && strings.Contains(e.Details, "NON EXISTENT")
	}
	if !found {
		t.Fatalf("no LDP state-change event in %+v", s.Events(50, ""))
	}
	if p := s.Protocols(); len(p) != 1 || p[0].Protocol != "LDP" {
		t.Fatalf("protocols = %+v", p)
	}
}

func TestHintsExplainStuckSessions(t *testing.T) {
	s := NewStore(DefaultConfig(), "isis1")
	snap := isisSnapshot(nil)
	snap.OSPFNeighbors = []model.OSPFNeighbor{{RouterID: "10.9.0.2", State: "ExStart/DR", Address: "172.21.0.3", Interface: "eth0"}}
	snap.BGPPeers = []model.BGPPeer{{Address: "172.21.0.4", State: "Active"}}
	snap.BFDPeers = []model.BFDPeer{{Peer: "172.21.0.3", TxMs: 100, Multiplier: 3, RemoteTxMs: 500, RemoteMultiplier: 5}}
	snap.Interfaces[0].RxErrors = 7
	s.Ingest(snap)

	var all strings.Builder
	for _, h := range s.Hints() {
		all.WriteString(h.Message + "\n")
	}
	for _, want := range []string{"MTU mismatch", "TCP session is not coming up", "BFD timers differ", "7 packet errors"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("no hint mentioning %q in:\n%s", want, all.String())
		}
	}
}

func TestCapacityRanksInterfacesByLoad(t *testing.T) {
	s := NewStore(DefaultConfig(), "isis1")
	first := isisSnapshot(nil)
	first.Interfaces = []model.Interface{{Name: "eth0", Up: true, SpeedMbps: 1000}, {Name: "eth1", Up: true, SpeedMbps: 10000}}
	s.Ingest(first)

	second := first
	second.Timestamp = first.Timestamp.Add(time.Second)
	second.Interfaces = []model.Interface{
		{Name: "eth0", Up: true, SpeedMbps: 1000, TxBytes: 12_500_000},
		{Name: "eth1", Up: true, SpeedMbps: 10000, TxBytes: 25_000_000},
	}
	s.Ingest(second)

	loads := s.Capacity()
	if loads[0].Name != "eth1" || loads[0].TxBps != 200e6 || loads[0].UtilizationPct != 2 {
		t.Fatalf("busiest = %+v", loads[0])
	}
	if loads[1].Name != "eth0" || loads[1].UtilizationPct != 10 || loads[1].PeakBps != 100e6 {
		t.Fatalf("second = %+v", loads[1])
	}
}

func TestBGPPrefixDropRaisesAlertEvent(t *testing.T) {
	s := NewStore(DefaultConfig(), "isis1")
	before := isisSnapshot(nil)
	before.BGPPeers = []model.BGPPeer{{Address: "172.21.0.4", State: "Established", PrefixesReceived: 100}}
	s.Ingest(before)

	after := isisSnapshot(nil)
	after.Timestamp = before.Timestamp.Add(2 * time.Second)
	after.BGPPeers = []model.BGPPeer{{Address: "172.21.0.4", State: "Established", PrefixesReceived: 60}}
	s.Ingest(after)

	for _, e := range s.Events(50, "") {
		if e.Type == "bgp-prefix-drop" && strings.Contains(e.Details, "100 to 60") {
			return
		}
	}
	t.Fatalf("no prefix-drop event: %+v", s.Events(50, ""))
}

func TestSearchEventsFindsPrefixHistory(t *testing.T) {
	s := NewStore(DefaultConfig(), "isis1")
	first := isisSnapshot(nil)
	first.Routes = []model.Route{{Prefix: "10.20.0.0/24", Protocol: "isis", Selected: true, NextHop: "172.21.0.3"}}
	s.Ingest(first)
	second := isisSnapshot(nil)
	second.Timestamp = first.Timestamp.Add(2 * time.Second)
	s.Ingest(second)

	hits := s.SearchEvents("10.20.0.0/24", 10)
	if len(hits) == 0 {
		t.Fatalf("no events mention the prefix: %+v", s.Events(50, ""))
	}
	if none := s.SearchEvents("203.0.113.9", 10); len(none) != 0 {
		t.Fatalf("unexpected hits %+v", none)
	}
}

func TestSearchEventsInHistoryDB(t *testing.T) {
	db, err := OpenHistory(t.TempDir()+"/h.db", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	s := NewStore(DefaultConfig(), "isis1")
	if err := s.UseHistory(db); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.event("isis1", "node", "route-added", "info", "10.50_0.0/24 (isis via 1.1.1.1)")
	s.mu.Unlock()
	if err := db.write(time.Now(), nil, nil, s.pending, nil, nil); err != nil {
		t.Fatal(err)
	}
	if hits, _ := db.SearchEvents("10.50_0", 10); len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	if hits, _ := db.SearchEvents("10.50x0", 10); len(hits) != 0 {
		t.Fatal("underscore must be literal, not a wildcard")
	}
}

func TestReportsDescribeStateAndIncidents(t *testing.T) {
	s := NewStore(DefaultConfig(), "isis1")
	s.Ingest(isisSnapshot(nil))
	state := s.StateReport()
	for _, want := range []string{"# Network state as seen by isis1", "isis2", "## Links", "isis1 → isis2 (isis)"} {
		if !strings.Contains(state, want) {
			t.Errorf("state report lacks %q:\n%s", want, state)
		}
	}
	incidents := s.Incidents(5)
	if len(incidents) == 0 {
		t.Fatal("start-up should have opened an incident")
	}
	report, ok := s.IncidentReport(incidents[0].ID)
	if !ok || !strings.Contains(report, "## Timeline") {
		t.Fatalf("incident report = %q ok=%v", report, ok)
	}
	if _, ok := s.IncidentReport(9999); ok {
		t.Fatal("unknown incident must not produce a report")
	}
}

func BenchmarkIngestLargeRouteTable(b *testing.B) {
	snap := isisSnapshot(nil)
	for i := 0; i < 20_000; i++ {
		snap.Routes = append(snap.Routes, model.Route{Prefix: fmt.Sprintf("%d.%d.%d.0/24", i>>16&255, i>>8&255, i&255), Protocol: "bgp", Selected: true,
			NextHops: []model.NextHop{{IP: "172.21.0.3", Interface: "eth0", Active: true}}})
	}
	s := NewStore(DefaultConfig(), "isis1")
	s.Ingest(snap)
	b.ResetTimer()
	for b.Loop() {
		snap.Timestamp = snap.Timestamp.Add(2 * time.Second)
		s.Ingest(snap)
	}
}
