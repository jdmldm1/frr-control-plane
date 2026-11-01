package agent

import (
	"strings"
	"testing"
	"time"
)

func TestRouteLookupExplainsTheWinner(t *testing.T) {
	s := NewStore(DefaultConfig(), "frr-control-plane")
	s.Ingest(labSnapshotA(time.Now()))

	for _, query := range []string{"10.255.0.3", "10.255.0.3/32"} {
		lookup, ok := s.RouteLookup(query, "")
		if !ok || lookup.Prefix != "10.255.0.3/32" || len(lookup.Candidates) != 2 {
			t.Fatalf("lookup %q = %+v, %v", query, lookup, ok)
		}
		best, loser := lookup.Candidates[0], lookup.Candidates[1]
		if !best.Selected || best.Protocol != "ospf" || len(best.NextHops) != 2 || best.Verdict != "best: lowest distance (110)" {
			t.Fatalf("winner = %+v", best)
		}
		if loser.Selected || loser.Protocol != "static" || loser.Verdict != "loses: distance 200 > 110" {
			t.Fatalf("loser = %+v", loser)
		}
		if best.NextHops[0].Via != "10.255.0.2" {
			t.Fatalf("next hop not resolved to a router: %+v", best.NextHops[0])
		}
	}
	if _, ok := s.RouteLookup("192.0.2.1", ""); ok {
		t.Fatal("unrouted address should not match")
	}
	var found bool
	for _, p := range s.RoutePrefixes("") {
		found = found || p.Prefix == "10.255.0.3/32" && p.Candidates == 2 && p.NextHops == 2
	}
	if !found {
		t.Fatalf("prefix list = %+v", s.RoutePrefixes(""))
	}
}

func TestChangesCollectEventsAndConfigDiffs(t *testing.T) {
	s, sim, c := newSimAgent(t)
	sim.tick(c)
	since := c.t
	sim.links[0].cost = 100
	sim.tick(c)

	changes := s.Changes("link", "frr-nyc>10.255.0.2:ospf", since.Add(-time.Second))
	types := map[string]bool{}
	for _, e := range changes.Events {
		types[e.Type] = true
	}
	if !types["config-change"] || !types["route-changed"] {
		t.Fatalf("event types = %v", types)
	}
	if len(changes.Configs) != 1 {
		t.Fatalf("configs = %+v", changes.Configs)
	}
	var diff []string
	for _, l := range changes.Configs[0].Lines {
		diff = append(diff, l.Op+strings.TrimSpace(l.Text))
	}
	if strings.Join(diff, ",") != "-ip ospf cost 10,+ip ospf cost 100" {
		t.Fatalf("config diff = %q", diff)
	}

	for _, e := range s.Changes("link", "nobody>nowhere:ospf", since.Add(-time.Second)).Events {
		if e.Type != "config-change" {
			t.Fatalf("unknown link got unrelated event: %+v", e)
		}
	}
	future := s.Changes("link", "frr-nyc>10.255.0.2:ospf", c.t.Add(time.Hour))
	if len(future.Events) != 0 || future.Events == nil || future.Configs == nil {
		t.Fatalf("an empty window must serialize as empty lists, got %+v", future)
	}
}
