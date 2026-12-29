package collector

import (
	"os"
	"testing"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name) // #nosec G304 -- test fixture
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseRoutesAllVRFs(t *testing.T) {
	routes, err := ParseRoutes(read(t, "route-vrf-all.json"))
	if err != nil {
		t.Fatal(err)
	}
	def, other := SplitVRFs(routes)
	if len(def) == 0 || len(other) != 1 || other[0].VRF != "red" || other[0].Prefix != "192.168.99.0/24" {
		t.Fatalf("default=%d other=%+v", len(def), other)
	}
	protocols := map[string]bool{}
	for _, r := range def {
		protocols[r.Protocol] = true
	}
	for _, want := range []string{"isis", "rip", "connected"} {
		if !protocols[want] {
			t.Errorf("no %s route in default VRF: %v", want, protocols)
		}
	}
}

func TestParseRoutesPlainStillWorks(t *testing.T) {
	routes, err := ParseRoutes(read(t, "route6.json"))
	if err != nil || len(routes) == 0 || routes[0].VRF != "" {
		t.Fatalf("routes=%v err=%v", routes, err)
	}
}

func TestParseISIS(t *testing.T) {
	neighbors, err := ParseISISNeighbors(read(t, "isis-neighbor-detail.json"))
	if err != nil || len(neighbors) != 1 {
		t.Fatalf("neighbors=%+v err=%v", neighbors, err)
	}
	n := neighbors[0]
	if !n.Up() || n.Interface != "eth0" || n.Level != 2 || n.Address == "" {
		t.Errorf("neighbor %+v", n)
	}
	plain, err := ParseISISNeighbors(read(t, "isis-neighbor.json"))
	if err != nil || len(plain) != 1 || plain[0].Interface != "eth0" || !plain[0].Up() {
		t.Errorf("plain neighbor %+v err=%v", plain, err)
	}
	routers, err := ParseISISDatabase(read(t, "isis-database.json"))
	if err != nil || len(routers) != 2 {
		t.Fatalf("routers=%+v err=%v", routers, err)
	}
	if routers[0].RouterID != "10.9.0.1" || len(routers[0].Neighbors) != 1 || routers[0].Metrics[0] != 10 {
		t.Errorf("router %+v", routers[0])
	}
	names := ParseISISHostnames([]byte("vrf     : default\nLevel  System ID      Dynamic Hostname\n2      0000.0000.0002 b32bfbfc5979   \n     * 0000.0000.0001 c63bef19584d\n"))
	if names["0000.0000.0002"] != "b32bfbfc5979" || names["0000.0000.0001"] != "c63bef19584d" {
		t.Errorf("hostnames %v", names)
	}
}

func TestParseRIPSources(t *testing.T) {
	sources := ParseRIPSources(read(t, "rip-status.txt"))
	if len(sources) != 1 || sources[0].Address != "172.21.0.3" {
		t.Fatalf("sources %+v", sources)
	}
}

func TestParseVersion(t *testing.T) {
	if v := ParseVersion([]byte("FRRouting 10.2.1_git (c63bef19584d) on Linux(6.18).\nCopyright")); v != "10.2.1" {
		t.Errorf("version %q", v)
	}
	if v := ParseVersion([]byte("garbage")); v != "" {
		t.Errorf("version %q", v)
	}
}

func TestCommandWrapper(t *testing.T) {
	r := NewVtyshRunner("docker exec frr vtysh", "/run/frr")
	want := []string{"docker", "exec", "frr", "vtysh", "--vty_socket", "/run/frr"}
	if len(r.Command) != len(want) {
		t.Fatalf("%v", r.Command)
	}
	for i := range want {
		if r.Command[i] != want[i] {
			t.Fatalf("%v", r.Command)
		}
	}
}

func TestParseBGPNeighborDetail(t *testing.T) {
	info, err := ParseBGPNeighbors(read(t, "bgp-neighbors-detail.json"))
	if err != nil || len(info) != 1 {
		t.Fatalf("info=%v err=%v", info, err)
	}
	d := info["172.21.0.12"].Detail
	if d.LocalAS != 65001 || !d.External || d.HoldSec != 180 || d.KeepaliveSec != 60 {
		t.Errorf("timers and AS: %+v", d)
	}
	if d.PrefixesAccepted != 1 || d.PrefixesSent != 2 || d.ConnectionsDropped != 1 || d.LastResetReason == "" || d.NotificationsReceived != 2 {
		t.Errorf("counters: %+v", d)
	}
}

func TestParseISISDatabaseFromOlderFRR(t *testing.T) {
	routers, err := ParseISISDatabase(read(t, "isis-database-9.1.json"))
	if err != nil || len(routers) != 1 || routers[0].RouterID != "10.8.0.2" || routers[0].Hostname == "" {
		t.Fatalf("routers=%+v err=%v", routers, err)
	}
	neighbors, err := ParseISISNeighbors(read(t, "isis-neighbor-detail-9.1.json"))
	if err != nil || len(neighbors) != 1 || !neighbors[0].Up() || neighbors[0].Address == "" {
		t.Fatalf("neighbors=%+v err=%v", neighbors, err)
	}
}

func TestOSPFRouterRolesAndAreas(t *testing.T) {
	routers, err := ParseOSPFRouterLSAs(read(t, "ospf-router-2area.json"))
	if err != nil {
		t.Fatal(err)
	}
	abrs := 0
	for _, r := range routers {
		if r.ABR {
			abrs++
			if len(r.Areas) < 2 {
				t.Errorf("an ABR sits in several areas: %+v", r)
			}
		}
	}
	if abrs == 0 {
		t.Fatal("no ABR found in a two-area database")
	}
}
