package agent

import "net/http"

func (a *api) reportRoutes() {
	a.mux.HandleFunc("GET /api/v1/report", func(w http.ResponseWriter, r *http.Request) {
		report := a.store.StateReport()
		if r.URL.Query().Get("incident") != "" {
			var found bool
			if report, found = a.store.IncidentReport(int64Param(r, "incident")); !found {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter - served as text/markdown
		_, _ = w.Write([]byte(report))
	})
}
