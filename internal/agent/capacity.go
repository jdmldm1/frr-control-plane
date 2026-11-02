package agent

import (
	"sort"
)

type InterfaceLoad struct {
	Name           string  `json:"name"`
	SpeedMbps      int     `json:"speedMbps,omitempty"`
	RxBps          float64 `json:"rxBps"`
	TxBps          float64 `json:"txBps"`
	PeakBps        float64 `json:"peakBps"`
	UtilizationPct float64 `json:"utilizationPct,omitempty"`
	Errors         uint64  `json:"errors,omitempty"`
}

func (s *Store) trackPeaks() {
	for name, bps := range s.txBps {
		s.peakBps[name] = max(s.peakBps[name], bps, s.rxBps[name])
	}
}

func (s *Store) Capacity() []InterfaceLoad {
	s.mu.Lock()
	defer s.mu.Unlock()
	loads := []InterfaceLoad{}
	if s.snap == nil {
		return loads
	}
	for _, i := range s.snap.Interfaces {
		load := InterfaceLoad{Name: i.Name, SpeedMbps: i.SpeedMbps, RxBps: s.rxBps[i.Name], TxBps: s.txBps[i.Name],
			PeakBps: s.peakBps[i.Name], Errors: i.RxErrors + i.TxErrors}
		if i.SpeedMbps > 0 {
			load.UtilizationPct = round2(100 * max(load.RxBps, load.TxBps) / (float64(i.SpeedMbps) * 1e6))
		}
		loads = append(loads, load)
	}
	sort.Slice(loads, func(a, b int) bool {
		return max(loads[a].RxBps, loads[a].TxBps) > max(loads[b].RxBps, loads[b].TxBps)
	})
	return loads
}
