package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var errNotFound = errors.New("not found")

func Handler(s *Store, static fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/v1/stream", func(w http.ResponseWriter, r *http.Request) { stream(s, w, r) })

	get := func(pattern string, fn func(*http.Request) (any, error)) {
		mux.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
			body, err := fn(r)
			switch {
			case errors.Is(err, errNotFound):
				http.NotFound(w, r)
			case err != nil:
				http.Error(w, err.Error(), http.StatusBadRequest)
			default:
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(body)
			}
		})
	}

	get("/api/v1/topology", func(r *http.Request) (any, error) { return s.Topology(), nil })
	get("/api/v1/reachability", func(r *http.Request) (any, error) { return s.Reachability(), nil })
	get("/api/v1/incidents", func(r *http.Request) (any, error) { return s.Incidents(intParam(r, "limit", 50)), nil })

	get("/api/v1/nodes/{id}", func(r *http.Request) (any, error) {
		detail, ok := s.NodeDetail(r.PathValue("id"))
		return detail, notFoundUnless(ok)
	})
	get("/api/v1/nodes/{id}/history", func(r *http.Request) (any, error) {
		return s.NodeHistory(r.PathValue("id"), historyRange(r)), nil
	})
	get("/api/v1/links/history", func(r *http.Request) (any, error) {
		return s.LinkHistory(r.URL.Query().Get("id"), historyRange(r)), nil
	})

	get("/api/v1/path", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		metric := q.Get("metric")
		if metric == "" {
			metric = "cost"
		}
		path, found := s.ShortestPath(q.Get("src"), q.Get("dst"), metric)
		return map[string]any{"src": q.Get("src"), "dst": q.Get("dst"), "metric": metric, "found": found, "path": path}, nil
	})

	get("/api/v1/events", func(r *http.Request) (any, error) {
		limit := intParam(r, "limit", 200)
		if text := r.URL.Query().Get("q"); text != "" {
			return s.SearchEvents(text, limit), nil
		}
		if until, ok := timeParam(r, "until"); ok {
			return s.EventsUntil(until, limit), nil
		}
		return s.Events(limit, r.URL.Query().Get("subject")), nil
	})

	get("/api/v1/routes", func(r *http.Request) (any, error) { return s.RoutePrefixes(r.URL.Query().Get("vrf")), nil })
	get("/api/v1/protocols", func(r *http.Request) (any, error) { return s.Protocols(), nil })
	get("/api/v1/capacity", func(r *http.Request) (any, error) { return s.Capacity(), nil })
	mux.HandleFunc("GET /api/v1/report", func(w http.ResponseWriter, r *http.Request) {
		report := s.StateReport()
		if id := r.URL.Query().Get("incident"); id != "" {
			number, _ := strconv.ParseInt(id, 10, 64)
			var ok bool
			if report, ok = s.IncidentReport(number); !ok {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write([]byte(report))
	})
	get("/api/v1/fleet", func(r *http.Request) (any, error) { return s.fleet.Statuses(), nil })
	get("/api/v1/hints", func(r *http.Request) (any, error) { return s.Hints(), nil })
	get("/api/v1/vrfs", func(r *http.Request) (any, error) { return s.VRFs(), nil })
	get("/api/v1/routes/lookup", func(r *http.Request) (any, error) {
		lookup, ok := s.RouteLookup(r.URL.Query().Get("q"), r.URL.Query().Get("vrf"))
		return lookup, notFoundUnless(ok)
	})
	get("/api/v1/changes", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		return s.Changes(q.Get("kind"), q.Get("id"), time.Now().Add(-historyRange(r))), nil
	})

	get("/api/v1/config/versions", func(r *http.Request) (any, error) { return s.ConfigVersions(), nil })
	get("/api/v1/config/versions/{id}", func(r *http.Request) (any, error) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		version, ok := s.ConfigVersion(id)
		return version, notFoundUnless(ok)
	})
	get("/api/v1/config/baseline", func(r *http.Request) (any, error) { return s.Baseline(), nil })
	mux.HandleFunc("POST /api/v1/config/baseline", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if err := s.SetBaseline(id); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	get("/api/v1/config/diff", func(r *http.Request) (any, error) {
		from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		to, _ := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
		a, okA := s.ConfigVersion(from)
		b, okB := s.ConfigVersion(to)
		return map[string]any{"from": a.ID, "to": b.ID, "lines": Diff(a.Text, b.Text)}, notFoundUnless(okA && okB)
	})

	get("/api/v1/trace", func(r *http.Request) (any, error) {
		flows := intParam(r, "flows", 3)
		if flows < 1 || flows > 8 {
			flows = 3
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		return s.Trace(ctx, r.URL.Query().Get("dst"), flows)
	})

	get("/api/v1/replay/frames", func(r *http.Request) (any, error) {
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
	get("/api/v1/replay/at", func(r *http.Request) (any, error) {
		at, ok := timeParam(r, "t")
		if !ok {
			return nil, errors.New("t (unix ms) required")
		}
		topo, found := s.ReplayAt(at)
		return topo, notFoundUnless(found)
	})

	if static != nil {
		mux.Handle("GET /", singlePage(static))
	}
	return mux
}

func notFoundUnless(ok bool) error {
	if ok {
		return nil
	}
	return errNotFound
}

func intParam(r *http.Request, name string, fallback int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil && n > 0 {
		return n
	}
	return fallback
}

func timeParam(r *http.Request, name string) (time.Time, bool) {
	ms, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	return time.UnixMilli(ms), err == nil
}

func historyRange(r *http.Request) time.Duration {
	d, err := time.ParseDuration(r.URL.Query().Get("range"))
	if err != nil || d <= 0 {
		return 10 * time.Minute
	}
	return min(d, 30*24*time.Hour)
}

func singlePage(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name := strings.TrimPrefix(r.URL.Path, "/"); name != "" {
			if _, err := fs.Stat(static, name); err != nil {
				r.URL.Path = "/"
			}
		}
		files.ServeHTTP(w, r)
	})
}

func stream(s *Store, w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	updates, unsubscribe := s.Subscribe()
	defer unsubscribe()

	send := func(data []byte) {
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	}
	topo := s.Topology()
	if first, err := json.Marshal(StreamMessage{Type: "topology", Topology: &topo}); err == nil {
		send(first)
	}
	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case data := <-updates:
			send(data)
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
