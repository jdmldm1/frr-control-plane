package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"frr-metrics/internal/model"
)

// Handler returns this node's HTTP API. If static is non-nil it also serves the
// dashboard build, falling back to index.html for client-side routes.
func Handler(s *Store, static fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	// Live positions: a GPS feed (or scripts/mover) pushes node positions here.
	mux.HandleFunc("POST /api/v1/positions", func(w http.ResponseWriter, r *http.Request) {
		var p map[string]model.Position
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&p); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.SetPositions(p)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/positions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.Positions())
	})

	mux.HandleFunc("GET /api/v1/topology", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.Topology())
	})

	mux.HandleFunc("GET /api/v1/nodes/{id}", func(w http.ResponseWriter, r *http.Request) {
		d, ok := s.NodeDetail(r.PathValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, d)
	})

	mux.HandleFunc("GET /api/v1/nodes/{id}/history", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.NodeHistory(r.PathValue("id"), span(r)))
	})

	mux.HandleFunc("GET /api/v1/links/history", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.LinkHistory(r.URL.Query().Get("id"), span(r)))
	})

	mux.HandleFunc("GET /api/v1/path", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		metric := q.Get("metric")
		if metric == "" {
			metric = "cost"
		}
		p, ok := s.ShortestPath(q.Get("src"), q.Get("dst"), metric)
		writeJSON(w, map[string]any{"src": q.Get("src"), "dst": q.Get("dst"), "metric": metric, "found": ok, "path": p})
	})

	mux.HandleFunc("GET /api/v1/reachability", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.Reachability())
	})

	mux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || limit <= 0 {
			limit = 200
		}
		// ?until=<unix ms> serves the log as it was at that time (replay).
		if until, err := strconv.ParseInt(r.URL.Query().Get("until"), 10, 64); err == nil {
			writeJSON(w, s.EventsUntil(time.UnixMilli(until), limit))
			return
		}
		writeJSON(w, s.Events(limit, r.URL.Query().Get("subject")))
	})

	mux.HandleFunc("GET /api/v1/incidents", func(w http.ResponseWriter, r *http.Request) {
		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || limit <= 0 {
			limit = 50
		}
		writeJSON(w, s.Incidents(limit))
	})

	mux.HandleFunc("GET /api/v1/config/versions", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.ConfigVersions())
	})
	mux.HandleFunc("GET /api/v1/config/versions/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64) // "current" -> 0
		v, ok := s.ConfigVersion(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, v)
	})
	mux.HandleFunc("GET /api/v1/config/diff", func(w http.ResponseWriter, r *http.Request) {
		from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		to, _ := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
		a, okA := s.ConfigVersion(from)
		b, okB := s.ConfigVersion(to)
		if !okA || !okB {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, map[string]any{"from": a.ID, "to": b.ID, "lines": Diff(a.Text, b.Text)})
	})

	mux.HandleFunc("GET /api/v1/trace", func(w http.ResponseWriter, r *http.Request) {
		flows, err := strconv.Atoi(r.URL.Query().Get("flows"))
		if err != nil || flows < 1 || flows > 8 {
			flows = 3
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		res, err := s.Trace(ctx, r.URL.Query().Get("dst"), flows)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, res)
	})

	// Replay: frame times in a window, and the topology at a moment.
	mux.HandleFunc("GET /api/v1/replay/frames", func(w http.ResponseWriter, r *http.Request) {
		to := time.Now()
		if ms, err := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64); err == nil {
			to = time.UnixMilli(ms)
		}
		from := to.Add(-time.Hour)
		if ms, err := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64); err == nil {
			from = time.UnixMilli(ms)
		}
		writeJSON(w, s.ReplayFrames(from, to))
	})
	mux.HandleFunc("GET /api/v1/replay/at", func(w http.ResponseWriter, r *http.Request) {
		ms, err := strconv.ParseInt(r.URL.Query().Get("t"), 10, 64)
		if err != nil {
			http.Error(w, "t (unix ms) required", http.StatusBadRequest)
			return
		}
		topo, ok := s.ReplayAt(time.UnixMilli(ms))
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, topo)
	})

	mux.HandleFunc("GET /api/v1/stream", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		ch, unsubscribe := s.Subscribe()
		defer unsubscribe()

		// Send the current state right away so the client renders immediately.
		topo := s.Topology()
		if b, err := json.Marshal(StreamMessage{Type: "topology", Topology: &topo}); err == nil {
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
		keepalive := time.NewTicker(15 * time.Second)
		defer keepalive.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case b := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", b)
				flusher.Flush()
			case <-keepalive.C:
				fmt.Fprint(w, ": keepalive\n\n")
				flusher.Flush()
			}
		}
	})

	if static != nil {
		files := http.FileServerFS(static)
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			p := strings.TrimPrefix(r.URL.Path, "/")
			if p != "" {
				if _, err := fs.Stat(static, p); err != nil {
					r.URL.Path = "/" // SPA fallback
				}
			}
			files.ServeHTTP(w, r)
		})
	}
	return cors(mux)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// cors allows a dashboard served from another origin (e.g. the Vite dev
// server) to call the API.
func cors(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// span reads the ?range= duration for history queries (default 10m, max 30d).
func span(r *http.Request) time.Duration {
	d, err := time.ParseDuration(r.URL.Query().Get("range"))
	if err != nil || d <= 0 {
		return 10 * time.Minute
	}
	return min(d, 30*24*time.Hour)
}
