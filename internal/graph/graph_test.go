package graph

import (
	"reflect"
	"testing"
)

func TestShortestPath(t *testing.T) {
	g := New()
	g.AddEdge(Edge{From: "a", To: "b", Weight: 1, ID: "ab"})
	g.AddEdge(Edge{From: "b", To: "c", Weight: 1, ID: "bc"})
	g.AddEdge(Edge{From: "a", To: "c", Weight: 5, ID: "ac"})
	g.AddEdge(Edge{From: "c", To: "a", Weight: 1, ID: "ca"})

	p, ok := g.ShortestPath("a", "c")
	if !ok || p.Cost != 2 || !reflect.DeepEqual(p.Nodes, []string{"a", "b", "c"}) ||
		!reflect.DeepEqual(p.Edges, []string{"ab", "bc"}) {
		t.Fatalf("a->c = %+v, %v", p, ok)
	}
	// Directed: b cannot reach a except via c.
	p, ok = g.ShortestPath("b", "a")
	if !ok || !reflect.DeepEqual(p.Nodes, []string{"b", "c", "a"}) {
		t.Fatalf("b->a = %+v, %v", p, ok)
	}
	g.AddNode("d")
	if _, ok := g.ShortestPath("a", "d"); ok {
		t.Fatal("a->d should be unreachable")
	}
	if r := g.Reachable("a"); !r["c"] || r["d"] {
		t.Fatalf("reachable(a) = %v", r)
	}
	if p, ok := g.ShortestPath("a", "a"); !ok || p.Cost != 0 || len(p.Nodes) != 1 {
		t.Fatalf("a->a = %+v", p)
	}
}
