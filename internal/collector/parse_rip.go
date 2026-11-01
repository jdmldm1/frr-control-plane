package collector

import (
	"net/netip"
	"strings"

	"frr-control-plane/internal/model"
)

// ParseRIPSources reads the "Routing Information Sources" table of `show ip rip status`.
func ParseRIPSources(out []byte) []model.RIPSource {
	var sources []model.RIPSource
	inTable := false
	for _, line := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "Routing Information Sources"):
			inTable = true
		case !inTable, trimmed == "", strings.HasPrefix(trimmed, "Gateway"):
		case strings.HasPrefix(trimmed, "Distance"):
			return sources
		default:
			if addr, err := netip.ParseAddr(strings.Fields(trimmed)[0]); err == nil {
				sources = append(sources, model.RIPSource{Address: addr.String()})
			}
		}
	}
	return sources
}
