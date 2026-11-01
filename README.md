# FRR Control Plane

A per-node monitor for [FRRouting](https://frrouting.org). One Go agent runs next to FRR, reads only that node's FRR, and serves a Svelte dashboard for that node. No central server, no config file: everything shown comes from FRR.

Test lab: [FRR-control-plane-lab](https://github.com/jdmldm1/FRR-control-plane-lab).

## Run

```bash
cd dashboard && npm install && npm run build && cd ..
go run ./cmd/agent -simulate -node frr-nyc     # http://localhost:8080, simulated 5-router mesh
```

Against real FRR, run `agent` where `vtysh` works. Docker image: `docker build -t frr-control-plane/agent .` (FRR image plus the agent).

## What a node sees

The node's own sessions are measured in both directions (throughput, one-way delay, loss, BFD). Everything else comes from what FRR knows:

| Link style | Source |
| --- | --- |
| solid | this node's OSPF, OSPFv3, BGP and static sessions |
| faint | adjacencies in the OSPF database |
| dotted | hops inferred from routes (ECMP included) |
| grey dashed | floating static in standby |

Other routers are named by their BGP hostname, else router ID. Their IPv6 loopbacks come from OSPFv3 and BGP; FRR does not say who originates inter-area OSPFv3 prefixes, so routers in another area have none. Probe targets are every router FRR knows.

## Features

Graph with animated traffic, reachability table, link table, shortest paths, real traceroute, incidents (events grouped per problem), replay of the last hours, running-config history with diffs, event log, webhook alerts, SQLite history.

## Configuration

Flags or environment variables; see `agent -h`. Common ones: `-history-db` (persist history), `-alert-webhook` (Slack-compatible), `-degraded-latency-ms`, `-degraded-loss-pct`, `-down-loss-pct`, `-interval`.

## API

`/api/v1/` `topology` · `stream` (SSE) · `nodes/{id}` · `nodes/{id}/history` · `links/history` · `path` · `reachability` · `events` · `incidents` · `trace` · `replay/frames` · `replay/at` · `config/versions` · `config/diff`

## Test

```bash
go test ./...
cd dashboard && npm run test:e2e     # PW_CHANNEL=chrome to use installed Chrome
```
