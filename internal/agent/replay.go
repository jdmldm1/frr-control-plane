package agent

import "time"

// ReplayFrames lists the times (unix ms) of topology frames between from and
// to: from SQLite when enabled, else the in-memory window.
func (s *Store) ReplayFrames(from, to time.Time) []int64 {
	if h := s.history(); h != nil {
		if ts, err := h.FrameTimes(from, to); err == nil {
			return ts
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []int64{}
	for _, f := range s.frames.items() {
		if !f.GeneratedAt.Before(from) && !f.GeneratedAt.After(to) {
			out = append(out, f.GeneratedAt.UnixMilli())
		}
	}
	return out
}

// ReplayAt returns the topology as this node saw it at t.
func (s *Store) ReplayAt(t time.Time) (Topology, bool) {
	if h := s.history(); h != nil {
		if topo, ok, err := h.FrameAt(t); err == nil {
			return topo, ok
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fs := s.frames.items()
	if len(fs) == 0 {
		return Topology{}, false
	}
	best := fs[0]
	for _, f := range fs {
		if f.GeneratedAt.After(t) {
			break
		}
		best = f
	}
	return best, true
}

// EventsUntil returns up to limit events at or before t, newest first.
func (s *Store) EventsUntil(t time.Time, limit int) []Event {
	if h := s.history(); h != nil {
		if evs, err := h.EventsUntil(t, limit); err == nil {
			return evs
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Event{}
	for i := len(s.events) - 1; i >= 0 && len(out) < limit; i-- {
		if !s.events[i].Time.After(t) {
			out = append(out, s.events[i])
		}
	}
	return out
}
