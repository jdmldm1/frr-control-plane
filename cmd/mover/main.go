// Command mover makes the kind lab geographic. Every tick it:
//
//   - moves the mobile node(s) along a loop of waypoints,
//   - pushes all node positions to every agent (POST /api/v1/positions), the
//     way a GPS or tracking feed would,
//   - sets each lab link's one-way delay to the fibre delay for the distance
//     between its ends (5 us/km) and, beyond the radio range, adds loss until
//     the link drops, using tc netem inside the kind node containers.
//
// Ctrl-C removes the impairments again.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"

	"frr-metrics/internal/geo"
	"frr-metrics/internal/model"
)

// labLinks mirrors scripts/up.sh: link name -> its two nodes and subnet octet.
var labLinks = []struct{ a, b, subnet string }{
	{"frr-control-plane", "frr-worker", "12"},
	{"frr-control-plane", "frr-worker3", "14"},
	{"frr-worker", "frr-worker2", "23"},
	{"frr-worker2", "frr-worker3", "34"},
	{"frr-worker", "frr-worker3", "24"},
	{"frr-control-plane", "frr-worker2", "13"},
}

// A western loop: Denver, Salt Lake City, Seattle, San Francisco, Los Angeles, Phoenix.
var defaultRoute = []model.Position{
	{Lat: 39.74, Lng: -104.99}, {Lat: 40.76, Lng: -111.89}, {Lat: 47.61, Lng: -122.33},
	{Lat: 37.77, Lng: -122.42}, {Lat: 34.05, Lng: -118.24}, {Lat: 33.45, Lng: -112.07},
}

type impairment struct {
	delayMs, lossPct float64
}

func main() {
	var (
		registry = flag.String("registry", "deploy/frr/nodes.json", "node registry (names, router IDs, home positions)")
		agents   = flag.String("agents", "http://localhost:8081,http://localhost:8082,http://localhost:8083,http://localhost:8084", "agent URLs to push positions to")
		mobile   = flag.String("mobile", "frr-worker3", "node that travels the route")
		speed    = flag.Float64("speed", 20000, "travel speed, km/h (fast, so a loop takes minutes)")
		rangeKm  = flag.Float64("range-km", 3000, "radio range: loss ramps up from 80% of it, links drop beyond it; 0 = fibre only")
		tick     = flag.Duration("tick", time.Second, "update interval")
		netem    = flag.Bool("netem", true, "apply delay/loss to the lab links with tc netem (needs docker)")
		once     = flag.Bool("once", false, "apply distance-based delays for the home positions once and exit")
		clearAll = flag.Bool("clear", false, "remove all netem impairments from the lab links and exit")
	)
	flag.Parse()

	if *clearAll {
		ifaces := map[string]string{}
		for _, l := range labLinks {
			for _, n := range []string{l.a, l.b} {
				if dev, err := iface(ifaces, n, l.subnet); err == nil {
					exec.Command("docker", "exec", n, "tc", "qdisc", "del", "dev", dev, "root").Run()
				}
			}
		}
		log.Print("cleared netem on all lab links")
		return
	}

	var reg map[string]model.Position
	b, err := os.ReadFile(*registry)
	if err != nil {
		log.Fatal(err)
	}
	if err := json.Unmarshal(b, &reg); err != nil {
		log.Fatal(err)
	}
	route := geo.Route{Waypoints: defaultRoute, SpeedKmh: *speed}
	if home, ok := reg[*mobile]; ok && !*once {
		route.Waypoints[0] = home
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ifaces := map[string]string{} // node|subnet -> interface
	applied := map[string]impairment{}
	client := &http.Client{Timeout: 2 * time.Second}
	start := time.Now()

	log.Printf("%s travels %.0f km at %.0f km/h (one loop every %s); radio range %.0f km",
		*mobile, route.Length(), *speed, time.Duration(route.Length() / *speed * float64(time.Hour)).Round(time.Second), *rangeKm)

	t := time.NewTicker(*tick)
	defer t.Stop()
	for {
		pos := map[string]model.Position{}
		for n, p := range reg {
			pos[n] = p
		}
		if !*once {
			pos[*mobile] = route.At(time.Since(start).Hours())
		}
		pushPositions(client, strings.Split(*agents, ","), pos)

		var status []string
		for _, l := range labLinks {
			km := geo.DistanceKm(pos[l.a], pos[l.b])
			imp := impairment{delayMs: math.Round(geo.FibreDelayMs(km)*2) / 2}
			if *rangeKm > 0 && !*once {
				imp.lossPct = math.Round(geo.LinkQuality(km, *rangeKm)/5) * 5
			}
			if *netem {
				for _, n := range []string{l.a, l.b} {
					key := n + "|" + l.subnet
					if applied[key] == imp {
						continue
					}
					if err := setNetem(ifaces, n, l.subnet, imp); err != nil {
						log.Printf("netem %s: %v", key, err)
						continue
					}
					applied[key] = imp
				}
			}
			s := fmt.Sprintf("%s-%s %4.0fkm %4.1fms", short(l.a), short(l.b), km, imp.delayMs)
			if imp.lossPct > 0 {
				s += fmt.Sprintf(" loss %3.0f%%", imp.lossPct)
			}
			status = append(status, s)
		}
		log.Printf("%s at %.2f,%.2f | %s", *mobile, pos[*mobile].Lat, pos[*mobile].Lng, strings.Join(status, " | "))
		if *once {
			return
		}
		select {
		case <-ctx.Done():
			if *netem {
				log.Print("clearing netem")
				for key := range applied {
					n, sub, _ := strings.Cut(key, "|")
					if dev, err := iface(ifaces, n, sub); err == nil {
						exec.Command("docker", "exec", n, "tc", "qdisc", "del", "dev", dev, "root").Run()
					}
				}
			}
			return
		case <-t.C:
		}
	}
}

func short(n string) string {
	return map[string]string{"frr-control-plane": "A", "frr-worker": "B", "frr-worker2": "C", "frr-worker3": "D"}[n]
}

func pushPositions(c *http.Client, agents []string, pos map[string]model.Position) {
	body, _ := json.Marshal(pos)
	for _, a := range agents {
		resp, err := c.Post(strings.TrimSpace(a)+"/api/v1/positions", "application/json", bytes.NewReader(body))
		if err != nil {
			continue // that agent may be restarting; the next tick retries
		}
		resp.Body.Close()
	}
}

// iface finds the interface on node holding the lab subnet 10.10.<subnet>.0/24.
func iface(cache map[string]string, node, subnet string) (string, error) {
	key := node + "|" + subnet
	if d, ok := cache[key]; ok {
		return d, nil
	}
	out, err := exec.Command("docker", "exec", node, "sh", "-c",
		fmt.Sprintf(`ip -o -4 addr show | awk '$4 ~ /^10\.10\.%s\./ {print $2; exit}'`, subnet)).Output()
	if err != nil {
		return "", err
	}
	d := strings.TrimSpace(string(out))
	if d == "" {
		return "", fmt.Errorf("no interface for 10.10.%s.0/24", subnet)
	}
	cache[key] = d
	return d, nil
}

func setNetem(cache map[string]string, node, subnet string, imp impairment) error {
	dev, err := iface(cache, node, subnet)
	if err != nil {
		return err
	}
	args := []string{"exec", node, "tc", "qdisc", "replace", "dev", dev, "root", "netem",
		"delay", fmt.Sprintf("%.1fms", imp.delayMs)}
	if imp.lossPct > 0 {
		args = append(args, "loss", fmt.Sprintf("%.0f%%", imp.lossPct))
	}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}
