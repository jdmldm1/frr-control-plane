# FRR Control Plane

A per-node monitor for [FRRouting](https://frrouting.org). One Go agent runs next to FRR, reads only that node's FRR through `vtysh`, and serves a dashboard for that node. No central server, no config file.

Test lab: [FRR-control-plane-lab](https://github.com/jdmldm1/FRR-control-plane-lab).

## Run

Build the image once (FRR base plus the agent and dashboard). The examples use it as `frr-control-plane`:

```bash
docker build -t frr-control-plane .      # or: podman build -t frr-control-plane .
```

Dashboard: `http://<host>:8080`. Set `AUTH_TOKEN` to require a token on the API.

### Try it without FRR

```bash
cd dashboard && npm install && npm run build && cd ..
go run ./cmd/agent -simulate -node frr-nyc
```

### Docker

Run FRR with a volume on its socket directory, then the agent in FRR's network namespace with the same volume:

```bash
docker run -d --name frr --privileged -v frr-run:/var/run/frr \
  -v ./daemons:/etc/frr/daemons -v ./frr.conf:/etc/frr/frr.conf \
  quay.io/frrouting/frr:10.2.1

docker run -d --name frr-agent --network container:frr \
  -v frr-run:/var/run/frr -e VTY_SOCKET=/var/run/frr \
  frr-control-plane
```

Or both at once: `docker compose -f deploy/docker/docker-compose.yml up -d`.

For an FRR container you can't change, run the agent anywhere `docker` works:

```bash
agent -vtysh "docker exec frr vtysh"
```

### Podman

Same commands with `podman`:

```bash
podman run -d --name frr --privileged -v frr-run:/var/run/frr \
  -v ./daemons:/etc/frr/daemons -v ./frr.conf:/etc/frr/frr.conf \
  quay.io/frrouting/frr:10.2.1

podman run -d --name frr-agent --network container:frr \
  -v frr-run:/var/run/frr -e VTY_SOCKET=/var/run/frr \
  frr-control-plane

podman compose -f deploy/docker/docker-compose.yml up -d
agent -vtysh "podman exec frr vtysh"
```

### Kubernetes

Agent as a sidecar next to FRR, sharing an `emptyDir` with its sockets:

```bash
kubectl apply -f deploy/kubernetes/frr-with-agent.yaml
kubectl -n frr get pods -o wide     # pods use hostNetwork: open http://<node-ip>:8080
```

### FRR you already run

The agent needs FRR's vty sockets (`/var/run/frr`) or a way to run `vtysh`. Pick by how your FRR runs:

| Your FRR | Do this |
| --- | --- |
| Host packages / systemd | `go build -o agent ./cmd/agent && ./agent` as root, or a user in the `frrvty` group. In a container instead: `docker run -d --network host -v /var/run/frr:/var/run/frr -e VTY_SOCKET=/var/run/frr frr-control-plane` |
| Container with a volume on `/var/run/frr` | The Docker/Podman commands above, reusing that volume |
| Container without one | Recreate it with `-v frr-run:/var/run/frr`, or use the exec form below (no restart) |
| Kubernetes pod (MetalLB, FRR-K8s, your own) | Add the `agent` container and a shared `emptyDir` at `/var/run/frr` in the FRR container, as in `frr-with-agent.yaml`. This restarts the pod. Without a restart, use the exec form |

Exec form, no changes to FRR, run where `docker`, `podman` or `kubectl` works:

```bash
agent -vtysh "docker exec frr vtysh"
agent -vtysh "kubectl exec -n frr pod/frr-abc12 -c frr -- vtysh"
```

It sees FRR's routing data, but probes and traceroute run from the agent's own network, so they are only meaningful when FRR uses the host network.

Probing, traceroute and kernel events need the agent in FRR's network namespace (`--network host` or `hostNetwork: true`). Without it everything else still works.

## What a node sees

Its own sessions are measured in both directions (throughput, one-way delay, loss, BFD). The rest comes from what FRR knows:

| Link style | Source |
| --- | --- |
| solid | this node's OSPF, OSPFv3, BGP, IS-IS, RIP and static sessions |
| faint | adjacencies in the OSPF or IS-IS database |
| dotted | hops inferred from routes (ECMP included) |
| grey dashed | floating static in standby |

Routers are named by BGP or IS-IS hostname, else router ID. A peer that never answers probes (no agent, or hardware) shows as unmeasured, not down.

## Supported FRR

Tested on 10.x with zebra, ospfd, ospf6d, bgpd, isisd, ripd, bfdd and staticd. Routes of every VRF are browsable in the route explorer; the graph uses the default VRF.

Not covered: PIM, LDP, EIGRP, Babel and EVPN neighbors, per-VRF routing sessions, multiple OSPF instances, and OSPFv3 loopbacks of routers in other areas.

## Features

Graph with animated traffic, reachability and link tables, shortest paths, traceroute, route explorer, incidents, replay, compare two moments, "what changed" per router or link, config history, event log, webhook alerts, SQLite history. Press `/` to search, `?` for shortcuts.

## Configuration

Flags or environment variables; see `agent -h`. Common: `VTY_SOCKET`, `AUTH_TOKEN`, `HISTORY_DB` (persist history), `ALERT_WEBHOOK` (Slack-compatible), `INTERVAL`.

## API

`/api/v1/` `topology` · `vrfs` · `stream` (SSE) · `nodes/{id}` · `links/history` · `path` · `reachability` · `events` · `incidents` · `routes` · `routes/lookup` · `changes` · `trace` · `replay/frames` · `replay/at` · `config/versions` · `config/diff`

## Test

```bash
go test ./...
cd dashboard && npm run test:e2e     # PW_CHANNEL=chrome to use installed Chrome
```
