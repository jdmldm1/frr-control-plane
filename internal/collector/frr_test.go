package collector

import (
	"context"
	"fmt"
	"os"
	"testing"
)

// Fixtures are trimmed versions of real FRR 10.x vtysh JSON output.

const ifaceJSON = `{
 "eth1":{"administrativeStatus":"up","operationalStatus":"up","mtu":1500,
   "ipAddresses":[{"address":"10.10.12.1/24","secondary":false}],
   "inputPackets":120,"inputBytes":9000,"outputPackets":130,"outputBytes":11000},
 "lo":{"administrativeStatus":"up","operationalStatus":"up","mtu":65536,
   "ipAddresses":[{"address":"127.0.0.1/8"},{"address":"10.255.0.1/32"}]}
}`

const routeJSON = `{
 "10.255.0.2/32":[{"prefix":"10.255.0.2/32","protocol":"ospf","selected":true,"distance":110,"metric":10,
   "nexthops":[{"ip":"10.10.12.2","afi":"ipv4","interfaceName":"eth1","active":true}]}],
 "10.10.12.0/24":[
   {"prefix":"10.10.12.0/24","protocol":"ospf","distance":110,"metric":10,"nexthops":[{"directlyConnected":true,"interfaceName":"eth1"}]},
   {"prefix":"10.10.12.0/24","protocol":"connected","selected":true,"nexthops":[{"directlyConnected":true,"interfaceName":"eth1","active":true}]}]
}`

const ospfNbrJSON = `{"neighbors":{"10.255.0.2":[{"priority":1,"state":"Full/DR","nbrState":"Full/DR",
  "upTimeInMsec":61000,"ifaceAddress":"10.10.12.2","ifaceName":"eth1:10.10.12.1"}]}}`

const ospfNbrOldJSON = `{"10.255.0.2":[{"state":"Init/DROther","address":"10.10.12.2","ifaceName":"eth1:10.10.12.1"}]}`

const bgpSumJSON = `{"ipv4Unicast":{"routerId":"10.255.0.2","as":65002,
  "peers":{"10.10.23.3":{"remoteAs":65003,"state":"Established","peerUptimeMsec":5000,"pfxRcd":2},
           "10.10.24.4":{"remoteAs":65004,"state":"Active","pfxRcd":0}}}}`

const bgpRoutesJSON = `{"routerId":"10.255.0.2","routes":{"10.255.0.3/32":[
  {"valid":true,"bestpath":true,"path":"65003","nexthops":[{"ip":"10.10.23.3"}]},
  {"valid":true,"path":"65001 65003","nexthops":[{"ip":"10.10.12.1"}]}]}}`

func TestParsers(t *testing.T) {
	ifs, err := ParseInterfaces([]byte(ifaceJSON))
	if err != nil || len(ifs) != 2 || ifs[0].Name != "eth1" || !ifs[0].Up || ifs[0].TxBytes != 11000 {
		t.Fatalf("interfaces = %+v, %v", ifs, err)
	}
	if got := loopbackAddress(ifs, false); got != "10.255.0.1" {
		t.Fatalf("loopback = %q", got)
	}

	rs, err := ParseRoutes([]byte(routeJSON))
	if err != nil || len(rs) != 3 {
		t.Fatalf("routes = %+v, %v", rs, err)
	}
	var ospf = rs[2]
	if ospf.Prefix != "10.255.0.2/32" || ospf.NextHop != "10.10.12.2" || ospf.Interface != "eth1" || !ospf.Selected {
		t.Fatalf("ospf route = %+v", ospf)
	}

	for _, js := range []string{ospfNbrJSON, ospfNbrOldJSON} {
		ns, err := ParseOSPFNeighbors([]byte(js))
		if err != nil || len(ns) != 1 || ns[0].Address != "10.10.12.2" || ns[0].Interface != "eth1" {
			t.Fatalf("ospf neighbors = %+v, %v", ns, err)
		}
	}

	ps, err := ParseBGPSummary([]byte(bgpSumJSON))
	if err != nil || len(ps) != 2 || !ps[0].Established() || ps[1].Established() || ps[0].PrefixesReceived != 2 {
		t.Fatalf("bgp peers = %+v, %v", ps, err)
	}

	br, err := ParseBGPRoutes([]byte(bgpRoutesJSON))
	if err != nil || len(br) != 1 || br[0].NextHop != "10.10.23.3" {
		t.Fatalf("bgp routes = %+v, %v", br, err)
	}
	if rid := routerIDFrom([]byte(bgpRoutesJSON)); rid != "10.255.0.2" {
		t.Fatalf("router id = %q", rid)
	}

	n, err := CountOSPFLSAs([]byte(`{"routerId":"1.1.1.1","areas":{"0.0.0.0":{"routerLinkStates":[{"lsId":"1.1.1.1"},{"lsId":"2.2.2.2"}],"networkLinkStates":[{"lsId":"10.10.12.2"}]}}}`))
	if err != nil || n != 3 {
		t.Fatalf("lsa count = %d, %v", n, err)
	}
}

type fakeRunner map[string]string

func (f fakeRunner) Run(_ context.Context, cmd string) ([]byte, error) {
	if out, ok := f[cmd]; ok {
		return []byte(out), nil
	}
	return nil, fmt.Errorf("unexpected command %q", cmd)
}

func TestCollectOnlyRunsDetectedDaemons(t *testing.T) {
	r := fakeRunner{
		"show daemons":         " mgmtd zebra ospfd staticd watchfrr",
		"show interface json":  ifaceJSON,
		"show ip route json":   routeJSON,
		"show ipv6 route json": `{}`,
		"show running-config":  "Building configuration...\n\nCurrent configuration:\n!\nfrr version 10.2.1\nhostname a\n!\n",
		// bgp commands deliberately absent: they must not be called.
		"show ip ospf neighbor json":         ospfNbrJSON,
		"show ip ospf interface json":        `{"interfaces":{"eth1":{"cost":10}}}`,
		"show ip ospf database json":         `{}`,
		"show ip ospf database router json":  `{}`,
		"show ip ospf database network json": `{}`,
		"show ip ospf json":                  `{"routerId":"10.255.0.1"}`,
	}
	c := &Collector{Node: "a", Runner: r, Prober: Prober{Port: 1, Count: 1, Timeout: 1}}
	s := c.Collect(context.Background(), nil)
	if len(s.Errors) != 0 {
		t.Fatalf("errors: %v", s.Errors)
	}
	if s.Config != "frr version 10.2.1\nhostname a\n!" {
		t.Fatalf("config = %q", s.Config)
	}
	if s.RouterID != "10.255.0.1" || len(s.Daemons) != 4 || len(s.OSPFNeighbors) != 1 || s.Interfaces[0].OSPFCost != 10 {
		t.Fatalf("snapshot = %+v", s)
	}
	if len(s.Probes) != 1 || s.Probes[0].Address != "10.10.12.2" || s.Probes[0].Kind != "link" {
		t.Fatalf("probes = %+v", s.Probes)
	}
}

// The testdata files are real FRR 10.2 output from node B of the kind lab.
func TestParseLSDBAndBGPNeighbors(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	rs, err := ParseOSPFRouterLSAs(read("ospf-router.json"))
	if err != nil || len(rs) != 2 || rs[0].RouterID != "10.255.0.1" {
		t.Fatalf("router lsas = %+v, %v", rs, err)
	}
	l := rs[0].Links[0]
	if l.Type != "transit" || l.ID != "10.10.12.2" || l.Data != "10.10.12.1" || l.Metric != 10 || rs[0].Links[1].Type != "stub" {
		t.Fatalf("router link = %+v", rs[0].Links)
	}
	ns, err := ParseOSPFNetworkLSAs(read("ospf-network.json"))
	if err != nil || len(ns) != 1 || ns[0].DR != "10.10.12.2" || len(ns[0].Routers) != 2 || ns[0].Mask != 24 {
		t.Fatalf("network lsas = %+v, %v", ns, err)
	}
	nb, err := ParseBGPNeighbors(read("bgp-neighbors.json"))
	if err != nil || nb["10.10.23.3"].RouterID != "10.255.0.3" || nb["10.10.23.3"].Hostname != "frr-worker2" {
		t.Fatalf("bgp neighbors = %+v, %v", nb, err)
	}
}

// Fixtures from the 4-node lab (FRR 10.2): BFD, OSPFv3, ECMP and IPv6 routes.
func TestParseLabFeatures(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	bfd, err := ParseBFDPeers(read("bfd-peers.json"))
	if err != nil || len(bfd) != 6 || bfd[0].Status != "up" || bfd[0].RxMs != 100 || bfd[0].Multiplier != 3 {
		t.Fatalf("bfd = %+v, %v", bfd, err)
	}
	n6, err := ParseOSPF6Neighbors(read("ospf6-neighbor.json"))
	if err != nil || len(n6) != 2 || !n6[0].Full() || n6[0].Interface != "eth1" || n6[0].UptimeSec <= 0 {
		t.Fatalf("ospf6 = %+v, %v", n6, err)
	}
	rs, err := ParseRoutes(read("route-ecmp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ecmp, floating bool
	for _, r := range rs {
		if r.Prefix == "10.255.0.3/32" && r.Protocol == "ospf" && r.Selected && len(r.ActiveNextHops()) == 2 {
			ecmp = true
		}
		if r.Prefix == "10.255.0.3/32" && r.Protocol == "static" && !r.Selected && r.Distance == 200 && len(r.ActiveNextHops()) == 1 {
			floating = true
		}
	}
	if !ecmp || !floating {
		t.Fatalf("ecmp=%v floating=%v", ecmp, floating)
	}
	r6, err := ParseRoutes(read("route6.json"))
	if err != nil || len(r6) == 0 {
		t.Fatalf("ipv6 routes = %d, %v", len(r6), err)
	}
}
