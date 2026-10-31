// Package graph is a small directed, weighted graph with Dijkstra shortest paths.
package graph

import (
	"container/heap"
	"math"
	"sort"
)

// Edge is a directed edge with a non-negative weight.
type Edge struct {
	From, To string
	Weight   float64
	ID       string // caller's identifier (e.g. link id)
}

// Digraph is an adjacency-list directed graph.
type Digraph struct {
	nodes map[string]bool
	out   map[string][]Edge
}

func New() *Digraph {
	return &Digraph{nodes: map[string]bool{}, out: map[string][]Edge{}}
}

func (g *Digraph) AddNode(n string) { g.nodes[n] = true }

// AddEdge adds a directed edge, creating its endpoints if needed.
func (g *Digraph) AddEdge(e Edge) {
	g.AddNode(e.From)
	g.AddNode(e.To)
	g.out[e.From] = append(g.out[e.From], e)
}

// Nodes returns the node names in sorted order.
func (g *Digraph) Nodes() []string {
	ns := make([]string, 0, len(g.nodes))
	for n := range g.nodes {
		ns = append(ns, n)
	}
	sort.Strings(ns)
	return ns
}

// Path is a shortest-path result.
type Path struct {
	Nodes []string `json:"nodes"`
	Edges []string `json:"edges"` // edge IDs along the path
	Cost  float64  `json:"cost"`
}

// ShortestPath runs Dijkstra from src to dst. ok is false when dst is unreachable.
func (g *Digraph) ShortestPath(src, dst string) (p Path, ok bool) {
	if !g.nodes[src] || !g.nodes[dst] {
		return Path{}, false
	}
	dist := map[string]float64{src: 0}
	prev := map[string]Edge{}
	pq := &queue{{node: src}}
	done := map[string]bool{}
	for pq.Len() > 0 {
		it := heap.Pop(pq).(item)
		if done[it.node] {
			continue
		}
		done[it.node] = true
		if it.node == dst {
			break
		}
		for _, e := range g.out[it.node] {
			nd := it.dist + e.Weight
			if d, seen := dist[e.To]; !seen || nd < d {
				dist[e.To] = nd
				prev[e.To] = e
				heap.Push(pq, item{node: e.To, dist: nd})
			}
		}
	}
	d, reached := dist[dst]
	if !reached {
		return Path{}, false
	}
	p.Cost = d
	for n := dst; n != src; {
		e := prev[n]
		p.Nodes = append(p.Nodes, n)
		p.Edges = append(p.Edges, e.ID)
		n = e.From
	}
	p.Nodes = append(p.Nodes, src)
	reverse(p.Nodes)
	reverse(p.Edges)
	return p, true
}

// Reachable returns the set of nodes reachable from src (including src).
func (g *Digraph) Reachable(src string) map[string]bool {
	seen := map[string]bool{src: true}
	stack := []string{src}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range g.out[n] {
			if !seen[e.To] {
				seen[e.To] = true
				stack = append(stack, e.To)
			}
		}
	}
	return seen
}

// Inf is returned as a cost for unreachable pairs.
var Inf = math.Inf(1)

func reverse[T any](s []T) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

type item struct {
	node string
	dist float64
}

type queue []item

func (q queue) Len() int           { return len(q) }
func (q queue) Less(i, j int) bool { return q[i].dist < q[j].dist }
func (q queue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)        { *q = append(*q, x.(item)) }
func (q *queue) Pop() any          { old := *q; it := old[len(old)-1]; *q = old[:len(old)-1]; return it }
