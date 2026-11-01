package agent

import (
	"fmt"
	"time"
)

type convergence struct {
	pending         bool
	trigger         time.Time
	lastRouteChange time.Time
	routeChanges    int
	lastMs          *float64
}

func (c *convergence) open(t time.Time) {
	if !c.pending {
		c.pending, c.trigger, c.routeChanges = true, t, 0
	} else if t.Before(c.trigger) {
		c.trigger = t
	}
}

func (c *convergence) route(t time.Time) {
	c.open(t)
	c.routeChanges++
	if t.After(c.lastRouteChange) {
		c.lastRouteChange = t
	}
}

func (s *Store) Kernel(kind, iface, prefix string, t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch kind {
	case "route-add", "route-del":
		s.kernelTimed = true
		s.routeChanged(t)
	case "link-up", "link-down":
		s.kernelTimed = true

		if s.conv.pending {
			s.finishConvergence()
		}
		s.conv.open(t)
		s.event(s.self, "node", "interface-change", sev(kind == "link-up"), fmt.Sprintf("kernel: %s carrier %s", iface, kind[5:]))
	}
}

func (s *Store) routeChanged(t time.Time) {
	c := &s.conv
	if c.pending {
		last := c.trigger
		if c.lastRouteChange.After(last) {
			last = c.lastRouteChange
		}
		if t.Sub(last) > 3*time.Second {
			s.finishConvergence()
		}
	}
	c.route(t)
}

func (s *Store) checkConvergence(now time.Time) {
	c := &s.conv
	if !c.pending {
		return
	}
	last := c.trigger
	if c.lastRouteChange.After(last) {
		last = c.lastRouteChange
	}
	if now.Sub(last) < 10*time.Second {
		return
	}
	s.finishConvergence()
}

func (s *Store) finishConvergence() {
	c := &s.conv
	c.pending = false
	if c.routeChanges == 0 || !c.lastRouteChange.After(c.trigger) && !c.lastRouteChange.Equal(c.trigger) {
		return
	}
	ms := float64(c.lastRouteChange.Sub(c.trigger).Microseconds()) / 1000
	c.lastMs = &ms
	detail := fmt.Sprintf("routes converged %.1f ms after the topology change (%d route changes)", ms, c.routeChanges)
	if !s.kernelTimed {
		detail = fmt.Sprintf("routes converged %.0f ms after the topology change (polling precision)", ms)
		if ms == 0 {

			detail = "routes converged within one polling interval of the topology change"
		}
	}
	s.event(s.self, "node", "convergence", "info", detail)
}
