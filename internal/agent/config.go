package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ConfigVersion is one distinct running configuration seen on this node.
type ConfigVersion struct {
	ID      int64     `json:"id"`
	Time    time.Time `json:"time"`
	Hash    string    `json:"hash"`
	Added   int       `json:"added"`
	Removed int       `json:"removed"`
	Text    string    `json:"text,omitempty"`
}

// DiffLine is one line of a unified-style diff: Op is " ", "+" or "-".
type DiffLine struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

const maxConfigVersions = 100

func configHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

// trackConfig records a new config version when the running config changes
// and emits a config-change event (the first version is a silent baseline).
func (s *Store) trackConfig(text string, now time.Time) {
	if text == "" {
		return
	}
	h := configHash(text)
	var prev *ConfigVersion
	if n := len(s.configs); n > 0 {
		prev = &s.configs[n-1]
		if prev.Hash == h {
			return
		}
	}
	v := ConfigVersion{ID: 1, Time: now.UTC(), Hash: h, Text: text}
	if prev != nil {
		v.ID = prev.ID + 1
		d := Diff(prev.Text, text)
		var changed []string
		for _, l := range d {
			switch l.Op {
			case "+":
				v.Added++
			case "-":
				v.Removed++
			}
			if l.Op != " " && len(changed) < 3 {
				changed = append(changed, l.Op+strings.TrimSpace(l.Text))
			}
		}
		detail := fmt.Sprintf("running config changed (+%d/-%d lines): %s", v.Added, v.Removed, strings.Join(changed, "; "))
		s.event(s.self, "node", "config-change", "warning", detail)
	}
	s.configs = append(s.configs, v)
	if len(s.configs) > maxConfigVersions {
		s.configs = s.configs[len(s.configs)-maxConfigVersions:]
	}
	if s.hist != nil {
		if err := s.hist.saveConfig(v); err != nil {
			s.event(s.self, "node", "history-error", "warning", "saving config version: "+err.Error())
		}
	}
}

// ConfigVersions lists versions newest first, without their text.
func (s *Store) ConfigVersions() []ConfigVersion {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ConfigVersion, 0, len(s.configs))
	for i := len(s.configs) - 1; i >= 0; i-- {
		v := s.configs[i]
		v.Text = ""
		out = append(out, v)
	}
	return out
}

// ConfigVersion returns one version with its text (id 0 = current).
func (s *Store) ConfigVersion(id int64) (ConfigVersion, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.configs) == 0 {
		return ConfigVersion{}, false
	}
	if id == 0 {
		return s.configs[len(s.configs)-1], true
	}
	for _, v := range s.configs {
		if v.ID == id {
			return v, true
		}
	}
	return ConfigVersion{}, false
}

// Diff is a line diff (longest common subsequence) from a to b.
func Diff(a, b string) []DiffLine {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	n, m := len(x), len(y)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if x[i] == y[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []DiffLine
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case x[i] == y[j]:
			out = append(out, DiffLine{" ", x[i]})
			i, j = i+1, j+1
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, DiffLine{"-", x[i]})
			i++
		default:
			out = append(out, DiffLine{"+", y[j]})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, DiffLine{"-", x[i]})
	}
	for ; j < m; j++ {
		out = append(out, DiffLine{"+", y[j]})
	}
	return out
}
