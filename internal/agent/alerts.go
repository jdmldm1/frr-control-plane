package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

// Alerter posts selected events to a webhook. The body is Slack-compatible
// ({"text": ...}) and also carries the structured event and the node name,
// so generic receivers can use it too.
type Alerter struct {
	URL         string
	MinSeverity string // info | warning | error
	node        string
	queue       chan Event
	recent      map[string]time.Time // dedupe key -> last sent
	client      *http.Client
}

// alertTypes are the event types worth waking someone for; route churn and
// interface noise stay in the log.
var alertTypes = map[string]bool{
	"link-state": true, "node-status": true, "daemon-change": true, "bfd-change": true, "neighbor-change": true,
}

var severityRank = map[string]int{"info": 0, "warning": 1, "error": 2}

// NewAlerter starts the delivery goroutine. It never blocks the caller: when
// the webhook is slow, alerts beyond the queue size are dropped and logged.
func NewAlerter(url, minSeverity, node string) *Alerter {
	a := &Alerter{URL: url, MinSeverity: minSeverity, node: node, queue: make(chan Event, 256),
		recent: map[string]time.Time{}, client: &http.Client{Timeout: 5 * time.Second}}
	go a.run()
	return a
}

func (a *Alerter) wants(e Event) bool {
	return alertTypes[e.Type] && severityRank[e.Severity] >= severityRank[a.MinSeverity]
}

// Send queues an event if it passes the filters.
func (a *Alerter) Send(e Event) {
	if a == nil || !a.wants(e) {
		return
	}
	select {
	case a.queue <- e:
	default:
		log.Printf("alert queue full, dropping: %s %s", e.Subject, e.Details)
	}
}

func (a *Alerter) run() {
	for e := range a.queue {
		// The same alert repeated within a minute (e.g. a flapping link) is sent once.
		key := e.Subject + "|" + e.Type + "|" + e.Details
		if last, ok := a.recent[key]; ok && e.Time.Sub(last) < time.Minute {
			continue
		}
		a.recent[key] = e.Time
		if len(a.recent) > 1000 {
			for k, t := range a.recent {
				if e.Time.Sub(t) > time.Minute {
					delete(a.recent, k)
				}
			}
		}
		icon := map[string]string{"info": "ℹ️", "warning": "⚠️", "error": "🔴"}[e.Severity]
		body, _ := json.Marshal(map[string]any{
			"text":  fmt.Sprintf("%s [%s] %s: %s", icon, a.node, e.Subject, e.Details),
			"node":  a.node,
			"event": e,
		})
		resp, err := a.client.Post(a.URL, "application/json", bytes.NewReader(body))
		if err != nil {
			log.Printf("alert webhook: %v", err)
			continue
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			log.Printf("alert webhook: %s", resp.Status)
		}
	}
}
