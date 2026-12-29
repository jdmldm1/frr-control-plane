package agent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPagerDutyPayload(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	pd := NewPagerDuty("routing-key")
	pd.URL = srv.URL
	err := pd.Notify("edge-1", Event{Type: "link-state", Severity: "error", Subject: "a>b:ospf", Details: "up -> down", Time: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	payload := body["payload"].(map[string]any)
	if body["routing_key"] != "routing-key" || body["event_action"] != "trigger" || payload["severity"] != "critical" || payload["source"] != "edge-1" {
		t.Fatalf("body = %+v", body)
	}
}

func TestWebhookReportsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 500) }))
	defer srv.Close()
	if err := NewWebhook(srv.URL).Notify("n", Event{Severity: "info"}); err == nil {
		t.Fatal("a 500 must surface as an error")
	}
}
