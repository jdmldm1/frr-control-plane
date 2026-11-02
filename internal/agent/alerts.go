package agent

import (
	"log"
	"strings"
	"time"
)

type Notifier interface {
	Name() string
	Notify(node string, e Event) error
}

type AlertRules struct {
	MinSeverity string
	Types       map[string]bool
}

var DefaultAlertTypes = []string{"link-state", "node-status", "daemon-change", "bfd-change", "neighbor-change", "bgp-prefix-drop", "config-drift"}

var severityRank = map[string]int{"info": 0, "warning": 1, "error": 2}

const (
	alertQueueSize = 256
	alertDedupe    = time.Minute
)

func ParseAlertTypes(list string) map[string]bool {
	types := map[string]bool{}
	for _, t := range strings.Split(list, ",") {
		if t = strings.TrimSpace(t); t != "" {
			types[t] = true
		}
	}
	return types
}

type Alerter struct {
	node      string
	rules     AlertRules
	notifiers []Notifier
	queue     chan Event
	recent    map[string]time.Time
}

func NewAlerter(node string, rules AlertRules, notifiers ...Notifier) *Alerter {
	if rules.Types == nil {
		rules.Types = ParseAlertTypes(strings.Join(DefaultAlertTypes, ","))
	}
	a := &Alerter{node: node, rules: rules, notifiers: notifiers, queue: make(chan Event, alertQueueSize), recent: map[string]time.Time{}}
	go a.run()
	return a
}

func (a *Alerter) wants(e Event) bool {
	return a.rules.Types[e.Type] && severityRank[e.Severity] >= severityRank[a.rules.MinSeverity]
}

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

func (a *Alerter) duplicate(e Event) bool {
	key := e.Subject + "|" + e.Type + "|" + e.Details
	if last, seen := a.recent[key]; seen && e.Time.Sub(last) < alertDedupe {
		return true
	}
	a.recent[key] = e.Time
	for k, t := range a.recent {
		if e.Time.Sub(t) > alertDedupe {
			delete(a.recent, k)
		}
	}
	return false
}

func (a *Alerter) run() {
	for e := range a.queue {
		if a.duplicate(e) {
			continue
		}
		for _, n := range a.notifiers {
			if err := n.Notify(a.node, e); err != nil {
				log.Printf("alert via %s: %v", n.Name(), err)
			}
		}
	}
}
