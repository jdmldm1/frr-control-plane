package collector

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"frr-control-plane/internal/model"
)

func ParseISISNeighbors(data []byte) ([]model.ISISNeighbor, error) {
	var raw struct {
		Areas []struct {
			Circuits []struct {
				Adj       string          `json:"adj"`
				Interface json.RawMessage `json:"interface"`
				Level     int             `json:"level"`
				State     string          `json:"state"`
			} `json:"circuits"`
		} `json:"areas"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse isis neighbors: %w", err)
	}
	var out []model.ISISNeighbor
	for _, a := range raw.Areas {
		for _, c := range a.Circuits {
			if c.Adj == "" {
				continue
			}
			n := model.ISISNeighbor{System: c.Adj, State: c.State, Level: c.Level}
			n.Interface = isisInterface(c.Interface, &n)
			out = append(out, n)
		}
	}
	return out, nil
}

// The plain listing gives the interface as a name; the detailed one as an object.
func isisInterface(raw json.RawMessage, n *model.ISISNeighbor) string {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return name
	}
	var detail struct {
		Name  string `json:"name"`
		State string `json:"state"`
		IPv4  struct {
			Address string `json:"ipv4"`
		} `json:"ipv4-address"`
	}
	if json.Unmarshal(raw, &detail) == nil {
		if n.State == "" {
			n.State = detail.State
		}
		n.Address = detail.IPv4.Address
	}
	return detail.Name
}

type isisLSP struct {
	LSP struct {
		ID string `json:"id"`
	} `json:"lsp"`
	Hostname string `json:"hostname"`
	IPv4     string `json:"ipv4"`
	ExtReach []struct {
		ID     string `json:"id"`
		Metric int    `json:"metric"`
	} `json:"extReach"`
}

// FRR before 10 prints one LSP inline per level entry; 10 and later list them under "lsps".
func (l isisLevel) lsps() []isisLSP {
	if l.LSP.ID != "" {
		return append([]isisLSP{l.isisLSP}, l.LSPs...)
	}
	return l.LSPs
}

type isisLevel struct {
	isisLSP
	LSPs []isisLSP `json:"lsps"`
}

func ParseISISDatabase(data []byte) ([]model.ISISRouter, error) {
	var raw struct {
		Areas []struct {
			Levels []isisLevel `json:"levels"`
		} `json:"areas"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse isis database: %w", err)
	}
	merged := map[string]*model.ISISRouter{}
	var order []string
	for _, a := range raw.Areas {
		for _, l := range a.Levels {
			for _, lsp := range l.lsps() {
				if !strings.HasSuffix(lsp.LSP.ID, ".00-00") {
					continue
				}
				name := lsp.Hostname
				if name == "" {
					name = strings.TrimSuffix(lsp.LSP.ID, ".00-00")
				}
				r, ok := merged[name]
				if !ok {
					r = &model.ISISRouter{Hostname: name}
					merged[name], order = r, append(order, name)
				}
				if r.RouterID == "" {
					r.RouterID = lsp.IPv4
				}
				for _, e := range lsp.ExtReach {
					r.Neighbors = append(r.Neighbors, strings.TrimSuffix(e.ID, ".00"))
					r.Metrics = append(r.Metrics, e.Metric)
				}
			}
		}
	}
	out := make([]model.ISISRouter, 0, len(order))
	for _, name := range order {
		out = append(out, *merged[name])
	}
	return out, nil
}

var systemID = regexp.MustCompile(`^[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}$`)

// ParseISISHostnames maps system IDs to dynamic hostnames from `show isis hostname`.
func ParseISISHostnames(out []byte) map[string]string {
	names := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(strings.TrimLeft(line, " *"))
		for i, w := range f {
			if systemID.MatchString(w) && i+1 < len(f) {
				names[w] = f[i+1]
			}
		}
	}
	return names
}
