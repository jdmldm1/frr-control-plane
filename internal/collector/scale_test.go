package collector

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func bigRouteTable(prefixes int) []byte {
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i < prefixes; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"%d.%d.%d.0/24":[{"prefix":"%d.%d.%d.0/24","protocol":"bgp","selected":true,"distance":20,"metric":0,`+
			`"nexthops":[{"ip":"10.0.0.%d","interfaceName":"eth0","active":true},{"ip":"10.0.1.%d","interfaceName":"eth1","active":true}]}]`,
			i>>16&255, i>>8&255, i&255, i>>16&255, i>>8&255, i&255, i%250+1, i%250+1)
	}
	b.WriteString("}")
	return []byte(b.String())
}

func BenchmarkParseFullTable(b *testing.B) {
	data := bigRouteTable(100_000)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for b.Loop() {
		if routes, err := ParseRoutes(data); err != nil || len(routes) != 100_000 {
			b.Fatalf("routes=%d err=%v", len(routes), err)
		}
	}
}

type countingRunner struct{ calls map[string]int }

func (r countingRunner) Run(_ context.Context, command string) ([]byte, error) {
	r.calls[command]++
	if strings.HasPrefix(command, "show ip route") {
		return bigRouteTable(25_000), nil
	}
	return []byte("{}"), nil
}

func TestLargeRouteTablesAreRefreshedOnTheSlowCadence(t *testing.T) {
	runner := countingRunner{calls: map[string]int{}}
	c := &Collector{Node: "n", Runner: runner, SlowEvery: 5, Prober: Prober{Port: 1, Count: 1, Timeout: time.Millisecond}}
	for range 10 {
		c.Collect(context.Background(), nil)
	}
	if got := runner.calls["show ip route vrf all json"]; got != 2 {
		t.Fatalf("fetched the big table %d times in 10 polls, want 2 (the first poll, then the fifth)", got)
	}
}
