package agent

import (
	"fmt"
	"strings"
)

type Drift struct {
	BaselineID int64      `json:"baselineId"`
	CurrentID  int64      `json:"currentId"`
	Drifted    bool       `json:"drifted"`
	Lines      []DiffLine `json:"lines"`
	Revert     []string   `json:"revert"`
}

func (s *Store) SetBaseline(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != 0 && s.configByID(id) == nil {
		return errNotFound
	}
	s.baseline = id
	if s.hist != nil {
		return s.hist.saveMeta(baselineKey, fmt.Sprint(id))
	}
	return nil
}

func (s *Store) configByID(id int64) *ConfigVersion {
	for i := range s.configs {
		if s.configs[i].ID == id {
			return &s.configs[i]
		}
	}
	return nil
}

func (s *Store) Baseline() Drift {
	s.mu.Lock()
	defer s.mu.Unlock()
	drift := Drift{BaselineID: s.baseline, Lines: []DiffLine{}, Revert: []string{}}
	base := s.configByID(s.baseline)
	if base == nil || len(s.configs) == 0 {
		return drift
	}
	current := s.configs[len(s.configs)-1]
	drift.CurrentID = current.ID
	for _, l := range Diff(base.Text, current.Text) {
		if l.Op != " " {
			drift.Lines = append(drift.Lines, l)
		}
	}
	drift.Drifted = len(drift.Lines) > 0
	drift.Revert = RevertPlan(base.Text, current.Text)
	return drift
}

func (s *Store) checkDrift(version ConfigVersion) {
	base := s.configByID(s.baseline)
	if base == nil {
		return
	}
	if version.ID == base.ID || version.Hash == base.Hash {
		s.event(s.self, "node", "config-drift", "info", fmt.Sprintf("running config matches baseline v%d again", base.ID))
		return
	}
	added, removed := 0, 0
	for _, l := range Diff(base.Text, version.Text) {
		switch l.Op {
		case "+":
			added++
		case "-":
			removed++
		}
	}
	s.event(s.self, "node", "config-drift", "warning", fmt.Sprintf("running config differs from baseline v%d (+%d/-%d lines)", base.ID, added, removed))
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

func undo(l DiffLine) string {
	if l.Op == "-" {
		return l.Text
	}
	trimmed := strings.TrimSpace(l.Text)
	if rest, negated := strings.CutPrefix(trimmed, "no "); negated {
		return strings.Repeat(" ", indentOf(l.Text)) + rest
	}
	return strings.Repeat(" ", indentOf(l.Text)) + "no " + trimmed
}

func commonPrefix(a, b []string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// RevertPlan lists the changed lines under their parent blocks, undoing each:
// added lines are negated with "no", removed lines are restored. Indentation shows the block.
func RevertPlan(baseline, current string) []string {
	var plan, parents, shown []string
	skipBelow := -1
	for _, l := range Diff(baseline, current) {
		indent := indentOf(l.Text)
		if skipBelow >= 0 && l.Op == "+" && indent > skipBelow {
			continue
		}
		skipBelow = -1
		for len(parents) > 0 && indentOf(parents[len(parents)-1]) >= indent {
			parents = parents[:len(parents)-1]
		}
		if l.Op == " " {
			parents = append(parents, l.Text)
			continue
		}
		plan = append(plan, parents[commonPrefix(shown, parents):]...)
		shown = append([]string(nil), parents...)
		plan = append(plan, undo(l))
		if l.Op == "+" {
			skipBelow = indent
		}
	}
	return plan
}
