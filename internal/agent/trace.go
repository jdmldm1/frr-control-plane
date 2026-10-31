package agent

import (
	"context"
	"errors"
	"strings"

	"frr-metrics/internal/model"
)

// Tracer runs a traceroute from this node to dst with several flows.
type Tracer func(ctx context.Context, dst string, flows int) ([]model.TraceFlow, error)

// TraceResult compares the path traffic really takes with the prediction.
type TraceResult struct {
	Dst       string      `json:"dst"`
	RouterID  string      `json:"routerId"`
	Predicted []string    `json:"predicted"` // shortest path in this node's view
	RouteVias []string    `json:"routeVias"` // next hops in the routing table
	Flows     []TraceView `json:"flows"`
	Paths     [][]string  `json:"paths"` // distinct paths the flows took
	// Matches is true when every flow left through a next hop of the route.
	Matches bool `json:"matches"`
}

// TraceView is a flow with its hops resolved to node names.
type TraceView struct {
	SrcPort int  `json:"srcPort"`
	Reached bool `json:"reached"`
	// Incomplete flows had a hop that did not answer (routers rate-limit
	// ICMP), so their path is not compared or counted.
	Incomplete bool       `json:"incomplete,omitempty"`
	Hops       []TraceHop `json:"hops"`
	Path       []string   `json:"path"`
}

// TraceHop is a hop with the node that answered.
type TraceHop struct {
	model.TraceHop
	Node string `json:"node,omitempty"`
}

// UseTracer enables /api/v1/trace.
func (s *Store) UseTracer(t Tracer) {
	s.mu.Lock()
	s.tracer = t
	s.mu.Unlock()
}

// Trace runs a traceroute to the named node and explains the result.
func (s *Store) Trace(ctx context.Context, dst string, flows int) (TraceResult, error) {
	s.mu.Lock()
	tracer := s.tracer
	names := make(map[string]string, len(s.addrNames)+len(s.topo.Nodes))
	for a, n := range s.addrNames {
		names[a] = n
	}
	for _, n := range s.topo.Nodes {
		names[n.RouterID] = n.ID // the destination answers from its router ID
	}
	var node *NodeView
	for i := range s.topo.Nodes {
		if s.topo.Nodes[i].ID == dst {
			n := s.topo.Nodes[i]
			node = &n
		}
	}
	s.mu.Unlock()
	if tracer == nil {
		return TraceResult{}, errors.New("traceroute is not available here (needs Linux raw sockets)")
	}
	if node == nil || node.Self {
		return TraceResult{}, errors.New("unknown destination")
	}
	res := TraceResult{Dst: dst, RouterID: node.RouterID, Predicted: []string{}, RouteVias: []string{}}
	if p, ok := s.ShortestPath(s.self, dst, "cost"); ok {
		res.Predicted = p.Nodes
	}
	if node.Route != nil {
		res.RouteVias = node.Route.Vias
	}
	raw, err := tracer(ctx, node.RouterID, flows)
	if err != nil && len(raw) == 0 {
		return res, err
	}
	seen := map[string]bool{}
	res.Matches = true
	complete := 0
	for _, f := range raw {
		tv := TraceView{SrcPort: f.SrcPort, Reached: f.Reached, Path: []string{s.self}}
		for _, h := range f.Hops {
			th := TraceHop{TraceHop: h, Node: names[h.Address]}
			tv.Hops = append(tv.Hops, th)
			if h.Address == "" {
				tv.Incomplete = true
			}
			if th.Node != "" && th.Node != tv.Path[len(tv.Path)-1] {
				tv.Path = append(tv.Path, th.Node)
			}
		}
		res.Flows = append(res.Flows, tv)
		if tv.Incomplete {
			continue
		}
		complete++
		if len(tv.Path) < 2 || !contains(res.RouteVias, tv.Path[1]) && tv.Path[1] != dst {
			res.Matches = false
		}
		if key := strings.Join(tv.Path, ">"); !seen[key] {
			seen[key] = true
			res.Paths = append(res.Paths, tv.Path)
		}
	}
	if complete == 0 {
		res.Matches = false
	}
	return res, nil
}
