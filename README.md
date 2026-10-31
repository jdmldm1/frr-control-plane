# FRR Node Monitor (FRR-metrics)

A test lab plus a per-node monitoring app for FreeRangeRouting. Every node runs FRR and, next to it, an agent. The agent queries only that node's FRR, builds that node's view of the network and serves that node's own dashboard. There is no central server and no Grafana.

```
            area 0                 area 1
   A ──OSPF+BFD── B ──OSPF+BFD──┐
   │  ╲             ╲  eBGP     C        dual-stack IPv4 + IPv6 (OSPFv2 + OSPFv3)
   │   ╲ floating    ╲  +BFD    │        A reaches C over two equal-cost paths
   │    ╲ static      D ──OSPF+BFD──┘    (via B and via D), with a floating static
   └──OSPF+BFD──────────┘                 A–C link as backup

 each node:  FRR ◀─vtysh─ agent ──▶ dashboard (this node only)   :8081 A · :8082 B · :8083 C · :8084 D
             agents exchange nothing except UDP probe packets
```

| Part | Path | Stack |
| --- | --- | --- |
| Agent | `cmd/agent`: collector (`internal/collector`), local view (`internal/agent`), Dijkstra (`internal/graph`) | Go, plus pure-Go SQLite (`modernc.org/sqlite`) |
| Dashboard | `dashboard/`, served by the agent | Svelte 5, Vite, Cytoscape.js, Leaflet (both lazy-loaded) |
| Lab | `deploy/`, `scripts/` | kind (4 nodes), FRR 10.2, iperf3, tc/netem |
| CI | `.github/workflows/ci.yml` | Go tests (race), dashboard build, Playwright smoke test, optional kind run |

## What a node can see

The agent uses only its local FRR, plus a static registry (`deploy/frr/nodes.json`) that holds each node's name, router ID, IPv6 loopback and map position. Links are labeled by how the node knows about them:

| Link | Source | Metrics |
| --- | --- | --- |
| **measured here** (solid) | This node's OSPF/OSPFv3 neighbors, BGP peers (IPv4 and IPv6) and static next hops, in both directions | Outbound: TX counters, forward one-way delay and forward loss. Inbound: RX counters, reverse delay and reverse loss. Plus RTT, jitter, BFD state, uptime and flaps. |
| **OSPF database** (faint) | Router- and network-LSAs for adjacencies between other routers in this node's areas | State and cost only |
| **inferred from routes** (dotted) | This node routes to R via neighbor N but sees no path from N to R. Every ECMP next hop gets its own inferred hop. | None |
| **standby** (grey dashed) | A floating static whose next hop works but which loses to a better route | Measured, but not used for paths |

Other routers' status comes from this node's end-to-end probes to their IPv4 router ID and IPv6 loopback, together with its own routes to them.

## Quick start without a cluster (simulator)

```bash
cd dashboard && npm install && npm run build && cd ..
go run ./cmd/agent -simulate -node frr-nyc              # http://localhost:8080, history in memory
go run ./cmd/agent -simulate -node frr-den -addr :8084 -history-db /tmp/den.db
```

The simulated nodes are `frr-nyc`, `frr-chi`, `frr-dal`, `frr-den` and `frr-sea`. To inject a fault, use the link panel buttons or `POST /api/v1/sim/fault {"a","b","kind":"down|latency|loss|clear|node-fail","value","for"}`. Latency and loss apply in the a→b direction only.

> On this machine `go env GOOS` is `linux`, so prefix local runs with `GOOS=windows`. For example: `GOOS=windows go test ./...`.

## Kind lab

Requires Docker, kind and kubectl. The scripts are bash, so on Windows use Git Bash.

```bash
scripts/up.sh                  # 4-node cluster, dual-stack per-link networks, agent image, FRR + agent, iperf
#   A http://localhost:8081   B http://localhost:8082   C http://localhost:8083   D http://localhost:8084

scripts/vtysh.sh a "show ip route 10.255.0.3"   # two ECMP next hops + the floating static
scripts/vtysh.sh b "show bfd peers brief"
scripts/traffic.sh start                        # iperf3 flows, incl. 4 parallel streams A->C spread over ECMP
scripts/fault.sh down a b                       # A reaches C via D only; BFD/carrier makes it ~10 ms
scripts/fault.sh loss a d 100%                  # BFD notices in ~300 ms, long before OSPF's 4 s dead timer
scripts/fault.sh delay a b 120ms 10ms           # degrades A->B only (netem is egress, so it is directional)
scripts/fault.sh clear a b
scripts/fault.sh stop-frr b
scripts/down.sh
```

| Node | Container | Loopbacks | Links |
| --- | --- | --- | --- |
| A | `frr-control-plane` | 10.255.0.1, fd00:255::1 | OSPF area 0 to B (eth1) and D (eth2), floating static to C (eth3) |
| B | `frr-worker` | 10.255.0.2, fd00:255::2 | Area border router: area 0 to A (eth1), area 1 to C (eth2), eBGP AS 65002 to D (eth3) |
| C | `frr-worker2` | 10.255.0.3, fd00:255::3 | OSPF area 1 to B (eth1) and D (eth2), floating static to A (eth3) |
| D | `frr-worker3` | 10.255.0.4, fd00:255::4 | Area border router: area 0 to A (eth1), area 1 to C (eth2), eBGP AS 65004 to B (eth3) |

- **Network layout:** every link is its own dual-stack Docker network (10.10.ij.0/24 and fd00:10:ij::/64). OSPFv2 and OSPFv3 run on every OSPF link, both with a fast BFD profile (100 ms × 3). BGP runs one session per address family, also with BFD.
- **Floating statics:** distance 200, so they only take over when OSPF loses the destination.
- **Partition case:** cutting A–B splits area 0. B's loopback then becomes unreachable from A, because the B–D BGP session isn't redistributed into OSPF. This is a deliberate case worth seeing.

Alerts go to any Slack-compatible webhook: `kubectl -n frr-metrics create configmap frr-alerts --from-literal=webhook=https://hooks.slack.com/...`, then restart the DaemonSet.

## How it works

**Collector** (inside the agent). Every 2s it runs `show daemons`, then only the collectors for the daemons it finds. Slow-changing data is refreshed every 5th poll, or straight away when an adjacency or interface changes.

| Command | Poll | Used for |
| --- | --- | --- |
| `show interface json` | fast | link state, MTU, counters (falls back to `/sys/class/net`) |
| `show ip route json`, `show ipv6 route json` | fast | routes, including every ECMP next hop and floating statics |
| `show ip ospf neighbor json`, `show ipv6 ospf6 neighbor json` | fast | adjacencies |
| `show bgp summary json`, `show bfd peers json` | fast | sessions |
| `show ip ospf interface / database router / database network json` | slow | costs, area topology |
| `show ip bgp json`, `show bgp neighbors json` | slow | best paths, peer router IDs and hostnames |

- **Kernel events:** on Linux the agent also listens on a netlink socket for route and carrier changes. That gives route convergence with millisecond timestamps. Without netlink (macOS, Windows, simulator), convergence is timed per poll.
- **Probes:** a small UDP echo protocol on port 7946, over IPv4 and IPv6.
  - The responder binds each address, stamps its receive time and counts the packets each probe sent. That gives one-way delay, and loss split into forward and reverse.
  - One-way delay is only shown while clocks agree, meaning every sample falls between 0 and the RTT. Otherwise the node reports "clock unsynced" and uses the RTT. Kind nodes share the host clock; real hardware needs NTP or PTP. `-one-way=false` turns it off.

**Local view.**
- **Link state:**
  - *down:* the protocol is down, BFD is down, the interface is down, or loss in that direction is at least 50%.
  - *degraded:* loss over 2%, or latency over 50 ms (one-way delay ×2 when available).
- **This node's health:** neighbors up (40 points), link probe loss and latency (40 points), daemons and collection errors (20 points).
- **History:** stored in SQLite on the node (`/var/lib/frr-metrics/history.db`, kept 7 days). It survives restarts and charts can show 10 minutes to 7 days. Without `-history-db`, history is kept in memory for about 10 minutes.
- **Alerts:** link state, node status, BFD, neighbor and daemon changes at or above `-alert-min-severity`. Repeats of the same alert within a minute are suppressed. Route churn stays in the log.

All thresholds are flags, for example `-degraded-latency-ms`, `-degraded-loss-pct`, `-down-loss-pct`, `-slow-every` and `-retention`.

| Endpoint (per node) | |
| --- | --- |
| `GET /api/v1/topology` | this node's view: nodes (routes with ECMP next hops, IPv4/IPv6 probes, clock) and links (`seen`, `bfd`, `note`, per-direction loss) |
| `GET /api/v1/stream` | SSE: `topology` on every poll, plus `events` |
| `GET /api/v1/nodes/{id}` · `/nodes/{id}/history?range=6h` | node detail (full snapshot only for this node) · history |
| `GET /api/v1/links/history?id=&range=24h` | link history, bucketed to about 300 points |
| `GET /api/v1/path?src=&dst=&metric=cost\|latency` | shortest path in this node's view (standby statics excluded) |
| `GET /api/v1/reachability` | this node to every known router: routes (ECMP), IPv4 and IPv6 probes, path |
| `GET /api/v1/events?limit=&subject=` | event log (persisted) |

## Tests

```bash
GOOS=windows go test ./...                          # parsers on real FRR 10.2 JSON (incl. BFD, OSPFv3, ECMP, IPv6),
                                                    # echo probes, Dijkstra, local view, ECMP/standby/BFD/IPv6,
                                                    # kernel-timed convergence, SQLite persistence, webhook alerts
cd dashboard && PW_CHANNEL=chrome npm run test:e2e  # browser smoke test against a simulated agent (CI uses Chromium)
```

CI (`.github/workflows/ci.yml`) runs the Go tests with `-race`, cross-builds the agent, builds the dashboard and runs the browser test on every push. The full kind lab, including a failover check, runs on manual dispatch.
