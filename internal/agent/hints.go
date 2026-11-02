package agent

import (
	"fmt"
	"strings"

	"frr-control-plane/internal/model"
)

type Hint struct {
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Message  string `json:"message"`
}

const bgpFlapThreshold = 3

var ospfStuckStates = []string{"ExStart", "Exchange", "Loading"}

func (s *Store) Hints() []Hint {
	s.mu.Lock()
	defer s.mu.Unlock()
	hints := []Hint{}
	if s.snap == nil {
		return hints
	}
	for _, check := range []func(*model.Snapshot) []Hint{ospfHints, bgpHints, isisHints, bfdHints, interfaceHints} {
		hints = append(hints, check(s.snap)...)
	}
	return hints
}

func ospfHints(snap *model.Snapshot) []Hint {
	var out []Hint
	for _, n := range snap.OSPFNeighbors {
		for _, stuck := range ospfStuckStates {
			if strings.HasPrefix(n.State, stuck) {
				out = append(out, Hint{"warning", n.RouterID, fmt.Sprintf("OSPF neighbor stuck in %s on %s: usually an MTU mismatch between the two ends", n.State, n.Interface)})
			}
		}
		if strings.HasPrefix(n.State, "Init") || strings.HasPrefix(n.State, "Down") {
			out = append(out, Hint{"warning", n.RouterID, fmt.Sprintf("OSPF neighbor %s on %s: hellos are one-way; check area, timers, authentication and ACLs", n.State, n.Interface)})
		}
	}
	return out
}

func bgpHints(snap *model.Snapshot) []Hint {
	var out []Hint
	for _, p := range snap.BGPPeers {
		switch p.State {
		case "Active", "Connect", "Idle":
			out = append(out, Hint{"warning", p.Address, fmt.Sprintf("BGP peer %s: the TCP session is not coming up; check reachability, the neighbor address and AS, and TCP 179", p.State)})
		case "OpenSent", "OpenConfirm":
			out = append(out, Hint{"warning", p.Address, fmt.Sprintf("BGP peer stuck in %s: check the remote AS, capabilities and timers", p.State)})
		}
		if d := p.Detail; d != nil && d.ConnectionsDropped >= bgpFlapThreshold {
			out = append(out, Hint{"warning", p.Address, fmt.Sprintf("BGP session dropped %d times; last reset: %s", d.ConnectionsDropped, d.LastResetReason)})
		}
	}
	return out
}

func isisHints(snap *model.Snapshot) []Hint {
	var out []Hint
	for _, n := range snap.ISISNeighbors {
		if !n.Up() {
			out = append(out, Hint{"warning", n.System, fmt.Sprintf("IS-IS adjacency %s on %s: check area addresses, level, authentication and MTU", n.State, n.Interface)})
		}
	}
	return out
}

func bfdHints(snap *model.Snapshot) []Hint {
	var out []Hint
	for _, b := range snap.BFDPeers {
		if b.RemoteMultiplier > 0 && (b.RemoteMultiplier != b.Multiplier || b.RemoteTxMs > 2*b.TxMs) {
			out = append(out, Hint{"info", b.Peer, fmt.Sprintf("BFD timers differ between the ends: local %d ms × %d, remote %d ms × %d; detection runs at %d ms",
				b.TxMs, b.Multiplier, b.RemoteTxMs, b.RemoteMultiplier, b.DetectMs())})
		}
	}
	return out
}

func interfaceHints(snap *model.Snapshot) []Hint {
	var out []Hint
	for _, i := range snap.Interfaces {
		if errors := i.RxErrors + i.TxErrors; errors > 0 && i.Up {
			out = append(out, Hint{"info", i.Name, fmt.Sprintf("%d packet errors counted on %s since boot; check cabling, duplex and MTU", errors, i.Name)})
		}
	}
	return out
}
