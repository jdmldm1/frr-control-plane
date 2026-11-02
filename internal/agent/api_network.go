package agent

import (
	"context"
	"net/http"
	"time"
)

const traceTimeout = 20 * time.Second

func (a *api) networkRoutes() {
	s := a.store
	a.get("/api/v1/topology", func(r *http.Request) (any, error) { return s.Topology(), nil })
	a.get("/api/v1/reachability", func(r *http.Request) (any, error) { return s.Reachability(), nil })
	a.get("/api/v1/protocols", func(r *http.Request) (any, error) { return s.Protocols(), nil })
	a.get("/api/v1/capacity", func(r *http.Request) (any, error) { return s.Capacity(), nil })
	a.get("/api/v1/hints", func(r *http.Request) (any, error) { return s.Hints(), nil })
	a.get("/api/v1/fleet", func(r *http.Request) (any, error) { return s.fleet.Statuses(), nil })
	a.get("/api/v1/incidents", func(r *http.Request) (any, error) { return s.Incidents(intParam(r, "limit", 50)), nil })

	a.get("/api/v1/nodes/{id}", func(r *http.Request) (any, error) {
		detail, ok := s.NodeDetail(r.PathValue("id"))
		return detail, notFoundUnless(ok)
	})
	a.get("/api/v1/path", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		metric := q.Get("metric")
		if metric == "" {
			metric = "cost"
		}
		path, found := s.ShortestPath(q.Get("src"), q.Get("dst"), metric)
		return map[string]any{"src": q.Get("src"), "dst": q.Get("dst"), "metric": metric, "found": found, "path": path}, nil
	})
	a.get("/api/v1/trace", func(r *http.Request) (any, error) {
		flows := intParam(r, "flows", 3)
		if flows < 1 || flows > 8 {
			flows = 3
		}
		ctx, cancel := context.WithTimeout(r.Context(), traceTimeout)
		defer cancel()
		return s.Trace(ctx, r.URL.Query().Get("dst"), flows)
	})
}
