package agent

import (
	"errors"
	"net/http"
	"time"
)

func (a *api) historyRoutes() {
	s := a.store
	a.get("/api/v1/events", func(r *http.Request) (any, error) {
		limit := intParam(r, "limit", 200)
		if text := r.URL.Query().Get("q"); text != "" {
			return s.SearchEvents(text, limit), nil
		}
		if until, ok := timeParam(r, "until"); ok {
			return s.EventsUntil(until, limit), nil
		}
		return s.Events(limit, r.URL.Query().Get("subject")), nil
	})
	a.get("/api/v1/nodes/{id}/history", func(r *http.Request) (any, error) {
		return s.NodeHistory(r.PathValue("id"), historyRange(r)), nil
	})
	a.get("/api/v1/links/history", func(r *http.Request) (any, error) {
		return s.LinkHistory(r.URL.Query().Get("id"), historyRange(r)), nil
	})
	a.get("/api/v1/replay/frames", func(r *http.Request) (any, error) {
		to, ok := timeParam(r, "to")
		if !ok {
			to = time.Now()
		}
		from, ok := timeParam(r, "from")
		if !ok {
			from = to.Add(-time.Hour)
		}
		return s.ReplayFrames(from, to), nil
	})
	a.get("/api/v1/replay/at", func(r *http.Request) (any, error) {
		at, ok := timeParam(r, "t")
		if !ok {
			return nil, errors.New("t (unix ms) required")
		}
		topo, found := s.ReplayAt(at)
		return topo, notFoundUnless(found)
	})
}
