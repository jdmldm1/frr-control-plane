package agent

import (
	"net/http"
	"strconv"
)

func (a *api) configRoutes() {
	s := a.store
	a.get("/api/v1/config/versions", func(r *http.Request) (any, error) { return s.ConfigVersions(), nil })
	a.get("/api/v1/config/versions/{id}", func(r *http.Request) (any, error) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		version, ok := s.ConfigVersion(id)
		return version, notFoundUnless(ok)
	})
	a.get("/api/v1/config/diff", func(r *http.Request) (any, error) {
		from, foundFrom := s.ConfigVersion(int64Param(r, "from"))
		to, foundTo := s.ConfigVersion(int64Param(r, "to"))
		return map[string]any{"from": from.ID, "to": to.ID, "lines": Diff(from.Text, to.Text)}, notFoundUnless(foundFrom && foundTo)
	})
	a.get("/api/v1/config/baseline", func(r *http.Request) (any, error) { return s.Baseline(), nil })
	a.mux.HandleFunc("POST /api/v1/config/baseline", func(w http.ResponseWriter, r *http.Request) {
		if err := s.SetBaseline(int64Param(r, "id")); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
