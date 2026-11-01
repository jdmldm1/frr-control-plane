# FRR Control Plane

A per-node monitor for [FRRouting](https://frrouting.org). One Go agent runs next to FRR, reads only that node's FRR, and serves a Svelte dashboard for that node. No central server, no config file: everything shown comes from FRR.

Test lab: [FRR-control-plane-lab](https://github.com/jdmldm1/FRR-control-plane-lab).

## Run

```bash
cd dashboard && npm install && npm run build && cd ..
go run ./cmd/agent -simulate -node frr-nyc     # http://localhost:8080, simulated 5-router mesh
```

The agent reaches FRR through `vtysh`. Pick whichever fits:

| Where FRR runs | How |
| --- | --- |
| Same host | `agent` (uses `vtysh` on `PATH`) |
| Docker / Podman | `deploy/docker/docker-compose.yml`: agent and FRR share a vty socket volume and network namespace. Works with `docker compose` and `podman compose` |
| Kubernetes | `deploy/kubernetes/frr-with-agent.yaml`: agent sidecar beside FRR sharing an `emptyDir` socket directory. Also valid for `podman kube play` |
| Anywhere, FRR in a container | `agent -vtysh "docker exec frr vtysh"`, `"podman exec frr vtysh"`, or `"kubectl exec -n frr pod/frr-x -c frr -- vtysh"` |

To monitor an FRR you already run, add the `agent` container and the shared socket volume to it, and set `VTY_SOCKET` to the socket directory. Probing, traceroute and kernel events need the agent in FRR's network namespace (`network_mode: host` or `hostNetwork: true`); without it, everything else still works.

Set `AUTH_TOKEN` to require a bearer token on the API. The dashboard asks for it once.

## What a node sees

The node's own sessions are measured in both directions (throughput, one-way delay, loss, BFD). Everything else comes from what FRR knows:

| Link style | Source |
| --- | --- |
| solid | this node's OSPF, OSPFv3, BGP and static sessions |
| faint | adjacencies in the OSPF database |
| dotted | hops inferred from routes (ECMP included) |
| grey dashed | floating static in standby |

Other routers are named by their BGP hostname, else router ID. Their IPv6 loopbacks come from OSPFv3 and BGP; FRR does not say who originates inter-area OSPFv3 prefixes, so routers in another area have none. Probe targets are every router FRR knows.

## Supported FRR

| Area | Support |
| --- | --- |
| Daemons | zebra, ospfd, ospf6d, bgpd, isisd, ripd, bfdd, staticd (version 10.x tested) |
| Adjacencies | OSPF, OSPFv3, BGP, IS-IS (neighbors and database), RIP (sources), static, BFD |
| VRFs | routes of every VRF, browsable in the route explorer; topology uses the default VRF |
| Routes | any protocol zebra installs, with ECMP and floating statics |

Not covered: other protocols' neighbors (PIM, LDP, EIGRP, Babel, EVPN), per-VRF routing sessions, multiple OSPF instances, and OSPFv3 loopbacks of routers in other areas. A peer that never answers probes (no agent, or hardware) shows as unmeasured instead of down.

## Features

Graph with animated traffic, reachability and link tables (with BFD detection times), shortest paths, real traceroute, route explorer (every candidate route and why one won), incidents, replay of the last hours, side-by-side comparison of two moments, a "what changed" panel per router or link, running-config history with diffs, event log, webhook alerts, SQLite history.

Press `/` to search, `?` for shortcuts (`g` then `g i r l p d c e` jumps between views).

## Configuration

Flags or environment variables; see `agent -h`. Common ones: `-history-db` (persist history), `-alert-webhook` (Slack-compatible), `-degraded-latency-ms`, `-degraded-loss-pct`, `-down-loss-pct`, `-interval`.

## API

`/api/v1/` `topology` · `vrfs` · `stream` (SSE) · `nodes/{id}` · `nodes/{id}/history` · `links/history` · `path` · `reachability` · `events` · `incidents` · `routes` · `routes/lookup` · `changes` · `trace` · `replay/frames` · `replay/at` · `config/versions` · `config/diff`

## Test

```bash
go test ./...
cd dashboard && npm run test:e2e     # PW_CHANNEL=chrome to use installed Chrome
```
