package agent

import (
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

type api struct {
	store *Store
	mux   *http.ServeMux
}

func Handler(s *Store, static fs.FS) http.Handler {
	a := &api{store: s, mux: http.NewServeMux()}
	a.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	a.mux.HandleFunc("GET /api/v1/stream", func(w http.ResponseWriter, r *http.Request) { stream(s, w, r) })
	a.networkRoutes()
	a.routingRoutes()
	a.configRoutes()
	a.historyRoutes()
	a.reportRoutes()
	if static != nil {
		a.mux.Handle("GET /", singlePage(static))
	}
	return a.mux
}

func (a *api) get(pattern string, fn func(*http.Request) (any, error)) {
	a.mux.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
		body, err := fn(r)
		switch {
		case errors.Is(err, errNotFound):
			http.NotFound(w, r)
		case err != nil:
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		}
	})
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

func int64Param(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	return n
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
		// nosemgrep: go.lang.security.audit.xss.no-fprintf-to-responsewriter.no-fprintf-to-responsewriter - server-sent event of our own JSON
		_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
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
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
