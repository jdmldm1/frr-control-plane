package agent

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Handler returns this node's HTTP API. If static is non-nil it also serves the
// dashboard build, falling back to index.html for client-side routes.
func Handler(s *Store, static fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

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
		writeJSON(w, s.Events(limit, r.URL.Query().Get("subject")))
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
