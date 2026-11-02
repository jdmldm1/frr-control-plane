package agent

import (
	"strings"
	"time"
)

func (s *Store) history() *HistoryDB {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hist
}

func query[T any](s *Store, fromDB func(*HistoryDB) (T, error), fromMemory func() T) T {
	if h := s.history(); h != nil {
		if out, err := fromDB(h); err == nil {
			return out
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return fromMemory()
}

func samplesOf[T any](rings map[string]*ring[T], id string) []T {
	if r, ok := rings[id]; ok {
		return r.items()
	}
	return []T{}
}

func (s *Store) LinkHistory(id string, span time.Duration) []LinkSample {
	return query(s, func(h *HistoryDB) ([]LinkSample, error) { return h.LinkHistory(id, span) },
		func() []LinkSample { return samplesOf(s.linkHist, id) })
}

func (s *Store) NodeHistory(id string, span time.Duration) []NodeSample {
	return query(s, func(h *HistoryDB) ([]NodeSample, error) { return h.NodeHistory(id, span) },
		func() []NodeSample { return samplesOf(s.nodeHist, id) })
}

func (s *Store) EventsUntil(t time.Time, limit int) []Event {
	return query(s, func(h *HistoryDB) ([]Event, error) { return h.EventsUntil(t, limit) },
		func() []Event {
			out := []Event{}
			for i := len(s.events) - 1; i >= 0 && len(out) < limit; i-- {
				if !s.events[i].Time.After(t) {
					out = append(out, s.events[i])
				}
			}
			return out
		})
}

func (s *Store) ReplayFrames(from, to time.Time) []int64 {
	return query(s, func(h *HistoryDB) ([]int64, error) { return h.FrameTimes(from, to) },
		func() []int64 {
			out := []int64{}
			for _, f := range s.frames.items() {
				if !f.GeneratedAt.Before(from) && !f.GeneratedAt.After(to) {
					out = append(out, f.GeneratedAt.UnixMilli())
				}
			}
			return out
		})
}

type replayFrame struct {
	topo  Topology
	found bool
}

func (s *Store) ReplayAt(t time.Time) (Topology, bool) {
	f := query(s, func(h *HistoryDB) (replayFrame, error) {
		topo, ok, err := h.FrameAt(t)
		return replayFrame{topo, ok}, err
	}, func() replayFrame {
		frames := s.frames.items()
		if len(frames) == 0 {
			return replayFrame{}
		}
		best := frames[0]
		for _, f := range frames {
			if f.GeneratedAt.After(t) {
				break
			}
			best = f
		}
		return replayFrame{best, true}
	})
	return f.topo, f.found
}

func (s *Store) SearchEvents(text string, limit int) []Event {
	needle := strings.ToLower(text)
	return query(s, func(h *HistoryDB) ([]Event, error) { return h.SearchEvents(text, limit) },
		func() []Event {
			out := []Event{}
			for i := len(s.events) - 1; i >= 0 && len(out) < limit; i-- {
				e := s.events[i]
				if strings.Contains(strings.ToLower(e.Subject+" "+e.Details), needle) {
					out = append(out, e)
				}
			}
			return out
		})
}
