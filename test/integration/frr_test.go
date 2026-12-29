//go:build integration

package integration

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"frr-control-plane/internal/agent"
	"frr-control-plane/internal/collector"
	"frr-control-plane/internal/model"
)

const (
	subnet       = "10.231.7.0/24"
	startTimeout = 5 * time.Minute
)

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput() // #nosec G204 G702 -- test helper running docker with test-built arguments
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func startRouter(t *testing.T, image, network string, n int) string {
	t.Helper()
	name := fmt.Sprintf("frr-it-%d-%d", os.Getpid(), n)
	docker(t, "create", "--name", name, "--network", network, "--ip", fmt.Sprintf("10.231.7.1%d", n), "--privileged", image)
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() }) // #nosec G204 -- test cleanup
	docker(t, "cp", "testdata/daemons", name+":/etc/frr/daemons")
	docker(t, "cp", fmt.Sprintf("testdata/node%d.conf", n), name+":/etc/frr/frr.conf")
	docker(t, "start", name)
	return name
}

func collect(name string) model.Snapshot {
	c := &collector.Collector{Node: name, Runner: collector.NewVtyshRunner("docker exec "+name+" vtysh", ""), Interval: time.Second,
		Prober: collector.Prober{Port: 1, Count: 1, Timeout: time.Millisecond}}
	return c.Collect(context.Background(), nil)
}

func converged(s model.Snapshot) bool {
	ospf := len(s.OSPFNeighbors) == 1 && s.OSPFNeighbors[0].Full()
	bgp := len(s.BGPPeers) == 1 && s.BGPPeers[0].Established()
	isis := len(s.ISISNeighbors) == 1 && s.ISISNeighbors[0].Up() && s.ISISNeighbors[0].Address != "" && knowsISISRouter(s, s.ISISNeighbors[0].System)
	return ospf && bgp && isis
}

func knowsISISRouter(s model.Snapshot, hostname string) bool {
	for _, r := range s.ISISRouters {
		if r.Hostname == hostname && r.RouterID != "" {
			return true
		}
	}
	return false
}

func TestRealFRR(t *testing.T) {
	image := os.Getenv("FRR_IMAGE")
	if image == "" {
		image = "quay.io/frrouting/frr:10.2.1"
	}
	network := fmt.Sprintf("frr-it-%d", os.Getpid())
	docker(t, "network", "create", "--subnet", subnet, network)
	t.Cleanup(func() { _ = exec.Command("docker", "network", "rm", network).Run() }) // #nosec G204 -- test cleanup
	first := startRouter(t, image, network, 1)
	startRouter(t, image, network, 2)

	var snap model.Snapshot
	deadline := time.Now().Add(startTimeout)
	for time.Now().Before(deadline) {
		if snap = collect(first); converged(snap) {
			break
		}
		time.Sleep(3 * time.Second)
	}
	if !converged(snap) {
		logs, _ := exec.Command("docker", "logs", "--tail", "60", first).CombinedOutput() // #nosec G204 -- container name built by the test
		t.Logf("%s logs:\n%s", first, logs)
		t.Fatalf("%s never converged: ospf=%+v bgp=%+v isis=%+v errors=%v", image, snap.OSPFNeighbors, snap.BGPPeers, snap.ISISNeighbors, snap.Errors)
	}
	t.Logf("%s reports FRR %s with daemons %v", image, snap.Version, snap.Daemons)

	if len(snap.Errors) != 0 {
		t.Errorf("collector errors: %v", snap.Errors)
	}
	if snap.Version == "" || snap.RouterID != "10.8.0.1" {
		t.Errorf("identity: version=%q routerId=%q", snap.Version, snap.RouterID)
	}
	if d := snap.BGPPeers[0].Detail; d == nil || d.HoldSec == 0 || d.LocalAS != 65001 {
		t.Errorf("bgp detail: %+v", snap.BGPPeers[0].Detail)
	}
	if len(snap.ISISRouters) < 1 || len(snap.Routes) == 0 {
		t.Errorf("isis routers=%d routes=%d", len(snap.ISISRouters), len(snap.Routes))
	}
	protocols := map[string]bool{}
	for _, table := range snap.Tables {
		protocols[table.Protocol] = true
	}
	for _, want := range []string{"LDP", "PIM", "VRRP"} {
		if !protocols[want] {
			t.Errorf("no %s table; got %v", want, protocols)
		}
	}

	store := agent.NewStore(agent.DefaultConfig(), first)
	store.Ingest(snap)
	links := map[string]bool{}
	for _, l := range store.Topology().Links {
		if l.Seen == agent.SeenLocal {
			links[l.Protocol] = true
		}
	}
	for _, want := range []string{"ospf", "bgp", "isis"} {
		if !links[want] {
			t.Logf("isis neighbors %+v routers %+v", snap.ISISNeighbors, snap.ISISRouters)
			t.Errorf("no local %s link in the topology; got %v", want, links)
		}
	}
}
