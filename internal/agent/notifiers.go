package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/smtp"
	"strings"
	"time"
)

const notifyTimeout = 5 * time.Second

var severityIcon = map[string]string{"info": "ℹ️", "warning": "⚠️", "error": "🔴"}

func alertText(node string, e Event) string {
	return fmt.Sprintf("%s [%s] %s: %s", severityIcon[e.Severity], node, e.Subject, e.Details)
}

func postJSON(client *http.Client, url string, body any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := client.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s", resp.Status)
	}
	return nil
}

// Webhook posts a Slack-style body, which Slack, Teams and Mattermost all accept.
type Webhook struct {
	URL    string
	client http.Client
}

func NewWebhook(url string) *Webhook {
	return &Webhook{URL: url, client: http.Client{Timeout: notifyTimeout}}
}

func (w *Webhook) Name() string { return "webhook" }

func (w *Webhook) Notify(node string, e Event) error {
	return postJSON(&w.client, w.URL, map[string]any{"text": alertText(node, e), "node": node, "event": e})
}

type PagerDuty struct {
	RoutingKey string
	URL        string
	client     http.Client
}

const pagerDutyEndpoint = "https://events.pagerduty.com/v2/enqueue"

func NewPagerDuty(routingKey string) *PagerDuty {
	return &PagerDuty{RoutingKey: routingKey, URL: pagerDutyEndpoint, client: http.Client{Timeout: notifyTimeout}}
}

func (p *PagerDuty) Name() string { return "pagerduty" }

func (p *PagerDuty) Notify(node string, e Event) error {
	severity := map[string]string{"error": "critical", "warning": "warning", "info": "info"}[e.Severity]
	return postJSON(&p.client, p.URL, map[string]any{
		"routing_key":  p.RoutingKey,
		"event_action": "trigger",
		"dedup_key":    node + "|" + e.Type + "|" + e.Subject,
		"payload":      map[string]any{"summary": alertText(node, e), "source": node, "severity": severity, "component": e.Subject},
	})
}

type Email struct {
	Addr, From, Username, Password string
	To                             []string
}

func (m *Email) Name() string { return "email" }

func (m *Email) Notify(node string, e Event) error {
	subject := fmt.Sprintf("[%s] %s: %s", node, e.Severity, e.Subject)
	message := "From: " + m.From + "\r\nTo: " + strings.Join(m.To, ", ") + "\r\nSubject: " + subject + "\r\n\r\n" + e.Details + "\r\n"
	var auth smtp.Auth
	if m.Username != "" {
		host, _, _ := strings.Cut(m.Addr, ":")
		auth = smtp.PlainAuth("", m.Username, m.Password, host)
	}
	return smtp.SendMail(m.Addr, auth, m.From, m.To, []byte(message))
}
