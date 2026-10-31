package collector

import (
	"context"
	"testing"
	"time"
)

func TestEchoProbeRoundTrip(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const port = 17946
	go ServeEcho(ctx, port)
	time.Sleep(100 * time.Millisecond)

	p := Prober{Port: port, Count: 4, Spacing: 5 * time.Millisecond, Timeout: 300 * time.Millisecond}
	res := p.ProbeAll(ctx, map[string]string{"127.0.0.1": "link", "127.0.0.2": "e2e"})
	if len(res) != 2 {
		t.Fatalf("results = %+v", res)
	}
	for _, r := range res {
		if r.Address == "127.0.0.2" {
			continue // not bound on every OS; only check it returned
		}
		if r.Received != 4 || r.LossPct != 0 || r.LatencyMs <= 0 || r.ForwardMs == nil || *r.ForwardMs > r.LatencyMs ||
			r.ForwardLossPct == nil || *r.ForwardLossPct != 0 || r.ReverseLossPct == nil || *r.ReverseLossPct != 0 || r.Clock != "synced" {
			t.Fatalf("probe = %+v", r)
		}
	}
}
