package collector

import (
	"encoding/json"
	"fmt"
	"frr-control-plane/internal/model"
	"sort"
)

func ParseBGPSummary(data []byte) ([]model.BGPPeer, error) {
	type peer struct {
		RemoteAs       int64   `json:"remoteAs"`
		State          string  `json:"state"`
		PfxRcd         int     `json:"pfxRcd"`
		PeerUptimeMsec float64 `json:"peerUptimeMsec"`
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse bgp summary: %w", err)
	}
	seen := map[string]bool{}
	var out []model.BGPPeer
	for _, afi := range raw {
		var a struct {
			Peers map[string]peer `json:"peers"`
		}
		if json.Unmarshal(afi, &a) != nil {
			continue
		}
		for addr, p := range a.Peers {
			if seen[addr] {
				continue
			}
			seen[addr] = true
			out = append(out, model.BGPPeer{Address: addr, RemoteAS: p.RemoteAs, State: p.State,
				PrefixesReceived: p.PfxRcd, UptimeSec: p.PeerUptimeMsec / 1000})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Address < out[b].Address })
	return out, nil
}

func ParseBGPRoutes(data []byte) ([]model.BGPRoute, error) {
	var raw struct {
		Routes map[string][]struct {
			Valid    bool   `json:"valid"`
			Bestpath bool   `json:"bestpath"`
			Path     string `json:"path"`
			Nexthops []struct {
				IP string `json:"ip"`
			} `json:"nexthops"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse bgp routes: %w", err)
	}
	var out []model.BGPRoute
	for prefix, paths := range raw.Routes {
		for _, p := range paths {
			if !p.Bestpath {
				continue
			}
			r := model.BGPRoute{Prefix: prefix, ASPath: p.Path}
			if len(p.Nexthops) > 0 {
				r.NextHop = p.Nexthops[0].IP
			}
			out = append(out, r)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Prefix < out[b].Prefix })
	return out, nil
}

type BGPNeighborInfo struct {
	RouterID string
	Hostname string
}

func ParseBGPNeighbors(data []byte) (map[string]BGPNeighborInfo, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse bgp neighbors: %w", err)
	}
	out := map[string]BGPNeighborInfo{}
	for addr, v := range raw {
		var n struct {
			RemoteRouterID string `json:"remoteRouterId"`
			Hostname       string `json:"hostname"`
		}
		if json.Unmarshal(v, &n) == nil && (n.RemoteRouterID != "" || n.Hostname != "") {
			if n.RemoteRouterID == "0.0.0.0" {
				n.RemoteRouterID = ""
			}
			out[addr] = BGPNeighborInfo{RouterID: n.RemoteRouterID, Hostname: n.Hostname}
		}
	}
	return out, nil
}

func ParseBFDPeers(data []byte) ([]model.BFDPeer, error) {
	var raw []struct {
		Peer             string  `json:"peer"`
		Local            string  `json:"local"`
		Interface        string  `json:"interface"`
		Status           string  `json:"status"`
		Uptime           float64 `json:"uptime"`
		ReceiveInterval  int     `json:"receive-interval"`
		TransmitInterval int     `json:"transmit-interval"`
		DetectMultiplier int     `json:"detect-multiplier"`
		RemoteTransmit   int     `json:"remote-transmit-interval"`
		RemoteMultiplier int     `json:"remote-detect-multiplier"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse bfd peers: %w", err)
	}
	out := make([]model.BFDPeer, 0, len(raw))
	for _, p := range raw {
		out = append(out, model.BFDPeer{Peer: p.Peer, Local: p.Local, Interface: p.Interface, Status: p.Status,
			UptimeSec: p.Uptime, RxMs: p.ReceiveInterval, TxMs: p.TransmitInterval, Multiplier: p.DetectMultiplier,
			RemoteTxMs: p.RemoteTransmit, RemoteMultiplier: p.RemoteMultiplier})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Peer < out[b].Peer })
	return out, nil
}
