package agent

import (
	"encoding/json"
)

type StreamMessage struct {
	Type     string    `json:"type"`
	Topology *Topology `json:"topology,omitempty"`
	Events   []Event   `json:"events,omitempty"`
}

func (s *Store) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, 32)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

func (s *Store) broadcastLocked(msg StreamMessage) {
	b, err := json.Marshal(msg)
	if err != nil {
		return
	}
	for ch := range s.subs {
		select {
		case ch <- b:
		default:
		}
	}
}
