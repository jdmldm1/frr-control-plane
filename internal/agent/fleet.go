package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	fleetInterval = 10 * time.Second
	fleetTimeout  = 4 * time.Second
)

type PeerStatus struct {
	URL           string         `json:"url"`
	Name          string         `json:"name,omitempty"`
	OK            bool           `json:"ok"`
	Error         string         `json:"error,omitempty"`
	FRRVersion    string         `json:"frrVersion,omitempty"`
	Nodes         map[string]int `json:"nodes,omitempty"`
	Links         map[string]int `json:"links,omitempty"`
	OpenIncidents int            `json:"openIncidents"`
	CheckedAt     time.Time      `json:"checkedAt"`
}

type Fleet struct {
	peers  []string
	token  string
	client http.Client

	mu       sync.Mutex
	statuses []PeerStatus
}

func NewFleet(peers []string, token string) *Fleet {
	f := &Fleet{token: token, client: http.Client{Timeout: fleetTimeout}}
	for _, p := range peers {
		if p = strings.TrimRight(strings.TrimSpace(p), "/"); p != "" {
			f.peers = append(f.peers, p)
		}
	}
	f.statuses = make([]PeerStatus, len(f.peers))
	for i, p := range f.peers {
		f.statuses[i] = PeerStatus{URL: p}
	}
	return f
}

func (f *Fleet) Run(ctx context.Context) {
	for {
		f.refresh()
		select {
		case <-ctx.Done():
			return
		case <-time.After(fleetInterval):
		}
	}
}

func (f *Fleet) refresh() {
	statuses := make([]PeerStatus, len(f.peers))
	var wg sync.WaitGroup
	for i, url := range f.peers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = f.check(url)
		}()
	}
	wg.Wait()
	f.mu.Lock()
	f.statuses = statuses
	f.mu.Unlock()
}

func (f *Fleet) check(url string) PeerStatus {
	status := PeerStatus{URL: url, CheckedAt: time.Now().UTC()}
	topo, err := f.fetchTopology(url)
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.OK, status.Name, status.FRRVersion, status.OpenIncidents = true, topo.Self, topo.FRRVersion, topo.OpenIncidents
	status.Nodes, status.Links = map[string]int{}, map[string]int{}
	for _, n := range topo.Nodes {
		status.Nodes[n.Status]++
	}
	for _, l := range topo.Links {
		status.Links[l.State]++
	}
	return status
}

func (f *Fleet) fetchTopology(url string) (Topology, error) {
	req, err := http.NewRequest(http.MethodGet, url+"/api/v1/topology", nil)
	if err != nil {
		return Topology{}, err
	}
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return Topology{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Topology{}, fmt.Errorf("%s", resp.Status)
	}
	var topo Topology
	return topo, json.NewDecoder(resp.Body).Decode(&topo)
}

func (f *Fleet) Statuses() []PeerStatus {
	if f == nil {
		return []PeerStatus{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]PeerStatus{}, f.statuses...)
}
