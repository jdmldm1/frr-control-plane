package main

import (
	"flag"
	"strings"

	"frr-control-plane/internal/agent"
)

type alertOptions struct {
	webhook, pagerDutyKey, minSeverity, types string
	smtpAddr, smtpFrom, smtpTo                string
	smtpUser, smtpPassword                    string
}

func (a *alertOptions) register() {
	flag.StringVar(&a.webhook, "alert-webhook", env("ALERT_WEBHOOK", ""), "Slack, Teams or Mattermost webhook URL")
	flag.StringVar(&a.pagerDutyKey, "alert-pagerduty-key", env("ALERT_PAGERDUTY_KEY", ""), "PagerDuty Events v2 routing key")
	flag.StringVar(&a.smtpAddr, "alert-smtp", env("ALERT_SMTP", ""), "SMTP server host:port for email alerts")
	flag.StringVar(&a.smtpFrom, "alert-email-from", env("ALERT_EMAIL_FROM", ""), "sender address for email alerts")
	flag.StringVar(&a.smtpTo, "alert-email-to", env("ALERT_EMAIL_TO", ""), "comma-separated recipients for email alerts")
	flag.StringVar(&a.smtpUser, "alert-smtp-user", env("ALERT_SMTP_USER", ""), "SMTP username")
	flag.StringVar(&a.smtpPassword, "alert-smtp-password", env("ALERT_SMTP_PASSWORD", ""), "SMTP password")
	flag.StringVar(&a.minSeverity, "alert-min-severity", env("ALERT_MIN_SEVERITY", "warning"), "lowest severity to alert on: info, warning, error")
	flag.StringVar(&a.types, "alert-types", env("ALERT_TYPES", strings.Join(agent.DefaultAlertTypes, ",")), "event types that raise alerts")
}

func (a alertOptions) notifiers() []agent.Notifier {
	var out []agent.Notifier
	if a.webhook != "" {
		out = append(out, agent.NewWebhook(a.webhook))
	}
	if a.pagerDutyKey != "" {
		out = append(out, agent.NewPagerDuty(a.pagerDutyKey))
	}
	if a.smtpAddr != "" && a.smtpTo != "" {
		out = append(out, &agent.Email{Addr: a.smtpAddr, From: a.smtpFrom, To: strings.Split(a.smtpTo, ","), Username: a.smtpUser, Password: a.smtpPassword})
	}
	return out
}

func (a alertOptions) build(node string) *agent.Alerter {
	notifiers := a.notifiers()
	if len(notifiers) == 0 {
		return nil
	}
	rules := agent.AlertRules{MinSeverity: a.minSeverity, Types: agent.ParseAlertTypes(a.types)}
	return agent.NewAlerter(node, rules, notifiers...)
}
