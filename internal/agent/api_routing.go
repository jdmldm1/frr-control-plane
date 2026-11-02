package agent

import (
	"net/http"
	"time"
)

func (a *api) routingRoutes() {
	s := a.store
	a.get("/api/v1/vrfs", func(r *http.Request) (any, error) { return s.VRFs(), nil })
	a.get("/api/v1/routes", func(r *http.Request) (any, error) { return s.RoutePrefixes(r.URL.Query().Get("vrf")), nil })
	a.get("/api/v1/routes/lookup", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		lookup, ok := s.RouteLookup(q.Get("q"), q.Get("vrf"))
		return lookup, notFoundUnless(ok)
	})
	a.get("/api/v1/changes", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		return s.Changes(q.Get("kind"), q.Get("id"), time.Now().Add(-historyRange(r))), nil
	})
}
