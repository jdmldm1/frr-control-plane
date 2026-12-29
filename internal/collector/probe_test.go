package collector

import (
	"testing"
	"time"

	"frr-control-plane/internal/model"
)

func TestEchoProbeRoundTrip(t *testing.T) {
	const port = 17946
	go func() {
		if err := ServeEcho(t.Context(), port); err != nil {
			t.Error(err)
		}
	}()
	time.Sleep(100 * time.Millisecond)

	prober := Prober{Port: port, Count: 4, Spacing: 5 * time.Millisecond, Timeout: 300 * time.Millisecond}
	results := prober.ProbeAll(t.Context(), map[string]string{"127.0.0.1": "link"})
	if len(results) != 1 {
		t.Fatalf("results = %+v", results)
	}
	r := results[0]
	switch {
	case r.Received != 4 || r.LossPct != 0:
		t.Fatalf("lost packets: %+v", r)
	case r.ForwardMs == nil || *r.ForwardMs > r.LatencyMs:
		t.Fatalf("one-way delay missing or above RTT: %+v", r)
	case r.ForwardLossPct == nil || *r.ForwardLossPct != 0 || r.ReverseLossPct == nil || *r.ReverseLossPct != 0:
		t.Fatalf("directional loss: %+v", r)
	case r.Clock != "synced":
		t.Fatalf("clock = %q", r.Clock)
	}
}

func TestSummarizeSplitsLossByDirection(t *testing.T) {
	prober := Prober{Count: 4}
	x := &exchange{rtt: []float64{1, -1, 1, -1}, forward: []float64{0.5, -1, 0.5, -1}, answered: true, arrived: 3}
	result := prober.summarize(model.Probe{Sent: 4}, x)
	if result.Received != 2 || result.LossPct != 50 || *result.ForwardLossPct != 25 {
		t.Fatalf("summary = %+v", result)
	}
	if reverse := *result.ReverseLossPct; reverse < 33 || reverse > 34 {
		t.Fatalf("reverse loss = %v, want a third", reverse)
	}
}
