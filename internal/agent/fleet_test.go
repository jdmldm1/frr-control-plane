package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFleetSummarizesPeersAndSurvivesFailures(t *testing.T) {
	sim := NewStore(DefaultConfig(), "frr-nyc")
	sim.Ingest(isisSnapshot(nil))
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/topology", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer peer-token" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(sim.Topology())
	})
	healthy := httptest.NewServer(mux)
	defer healthy.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()

	f := NewFleet([]string{healthy.URL + "/", dead.URL}, "peer-token")
	f.refresh()
	got := f.Statuses()
	if len(got) != 2 {
		t.Fatalf("statuses = %+v", got)
	}
	if !got[0].OK || got[0].Name != "isis1" || got[0].Nodes["healthy"]+got[0].Nodes["unknown"]+got[0].Nodes["degraded"] == 0 || got[0].CheckedAt.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("healthy peer = %+v", got[0])
	}
	if got[1].OK || got[1].Error == "" {
		t.Fatalf("dead peer = %+v", got[1])
	}
	if (*Fleet)(nil).Statuses() == nil {
		t.Fatal("no fleet must still give an empty list")
	}
}
