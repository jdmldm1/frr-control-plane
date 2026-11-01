# FRR Control Plane

Control plane dashboard for [FRRouting](https://frrouting.org). Go based agent runs next to FRR, reads only that node's FRR through and serves a svelte dashboard for that node.

The dashboard is served at `http://<host>:8080`.

Want to test it? Spool up a quick test lab with this ->  [FRR-control-plane-lab](https://github.com/jdmldm1/FRR-control-plane-lab).

## Screenshots

| | |
| --- | --- |
| **Graph**: live links, ECMP, per-router detail | **Route explorer**: every candidate and why one won |
| ![Graph](docs/screenshots/graph.png) | ![Routes](docs/screenshots/routes.png) |
| **Links**: state, latency, loss, BFD | **Incidents**: grouped failures with replay |
| ![Links](docs/screenshots/links.png) | ![Incidents](docs/screenshots/incidents.png) |
| **Compare** two moments | **Config**: running-config history with diffs |
| ![Compare](docs/screenshots/compare.png) | ![Config](docs/screenshots/config.png) |

## Monitor an FRR you already run

Build once (needs Go and Node), from the repo root:

```bash
(cd dashboard && npm ci && npm run build) && go build -o agent ./cmd/agent
```

Then pick where your FRR runs.

### FRR on this host

```bash
sudo ./agent
```

### FRR in a Docker or Podman container

No change to FRR needed:

```bash
./agent -vtysh "docker exec frr vtysh"       # or: podman exec frr vtysh
```

Replace `frr` with the container name.

### FRR in Kubernetes

No change to FRR needed:

```bash
./agent -vtysh "kubectl exec -n frr pod/frr-abc12 -c frr -- vtysh"
```

Use any pod and container name that has `vtysh`. Run one agent per FRR you want a dashboard for.

### Limits of attaching from outside

Routing data, history, incidents and config diffs all work. Probes, traceroute and kernel events run from the agent's own network, so they only mean something when the agent shares FRR's network. To get that, run the agent as a container beside FRR:

| FRR runs as | Agent container |
| --- | --- |
| Host packages | `docker run -d --network host -v /var/run/frr:/var/run/frr -e VTY_SOCKET=/var/run/frr frr-control-plane` |
| Docker/Podman container started with `-v frr-run:/var/run/frr` | `docker run -d --network container:frr -v frr-run:/var/run/frr -e VTY_SOCKET=/var/run/frr frr-control-plane` |
| Kubernetes pod | add the `agent` container and a shared `emptyDir` at `/var/run/frr` to the pod, as in `deploy/kubernetes/frr-with-agent.yaml` (restarts the pod) |

Build the image with `docker build -t frr-control-plane .` (or `podman build`). Use `podman` instead of `docker` in the commands above.

## Install FRR and the agent together

```bash
docker compose -f deploy/docker/docker-compose.yml up -d      # or: podman compose
```

### Kubernetes

One pod per node (FRR plus the agent, `hostNetwork`), configured by the ConfigMap in `deploy/kubernetes/frr-config.yaml`. Edit it first.

```bash
kubectl create namespace frr
kubectl apply -n frr -f deploy/kubernetes/
```

Open `http://<node-ip>:8080`. For a token: `kubectl -n frr create secret generic frr-control-plane --from-literal=token=...`.

### Zarf (air-gapped or packaged)

[Zarf](https://zarf.dev) bundles the manifests and both images into one package. Build the image locally (no registry needed), create the package, then deploy it to a cluster that ran `zarf init`:

```bash
docker build -t ghcr.io/jdmldm1/frr-control-plane:0.1.0 .
zarf package create . --confirm
zarf package deploy zarf-package-frr-control-plane-*.tar.zst --set AUTH_TOKEN=... --confirm
```

## Try it without FRR

```bash
(cd dashboard && npm ci && npm run build) && go run ./cmd/agent -simulate -node frr-nyc
```

Set `AUTH_TOKEN` on any of the above to require a token on the API.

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
