package agent

func (s *Store) event(subject, kind, typ, severity, details string) {
	s.nextID++
	e := Event{ID: s.nextID, Time: s.now().UTC(), Subject: subject, Kind: kind, Type: typ, Severity: severity, Details: details}
	s.events = append(s.events, e)
	if over := len(s.events) - s.cfg.MaxEvents; over > 0 {
		s.events = append([]Event(nil), s.events[over:]...)
	}
	s.pending = append(s.pending, e)
	s.observeIncident(e)
	s.alerter.Send(e)
}

func (s *Store) Events(limit int, subject string) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eventsLocked(limit, subject)
}

func (s *Store) eventsLocked(limit int, subject string) []Event {
	out := []Event{}
	for i := len(s.events) - 1; i >= 0 && len(out) < limit; i-- {
		e := s.events[i]
		if subject == "" || e.Subject == subject || (e.Kind == "link" && linkTouches(e.Subject, subject)) {
			out = append(out, e)
		}
	}
	return out
}
