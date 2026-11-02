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
| solid | this node's OSPF, OSPFv3, BGP, IS-IS, RIP, LDP, PIM and static sessions |
| faint | adjacencies in the OSPF or IS-IS database |
| dotted | hops inferred from routes (ECMP included) |
| grey dashed | floating static in standby |

Routers are named by BGP or IS-IS hostname, else router ID. A peer that never answers probes (no agent, or hardware) shows as unmeasured, not down.

## Supported FRR

CI runs against real FRR 9.1, 10.2 and 10.4. FRR 8.5.4 passed the same test when run by hand (its zebra stalls on the CI runners' kernel, so it is not in CI). FRR 7.x works for OSPF and BGP only.

| Area | What you get |
| --- | --- |
| OSPF, OSPFv3, BGP, IS-IS, RIP, static, BFD | links, health, incidents, hints; BGP detail (timers, prefixes, flaps, last reset); OSPF areas and ABR/ASBR roles |
| VRFs | routes, BGP peers and OSPF neighbors of every VRF |
| LDP, PIM, VRRP, EVPN, EIGRP, Babel, NHRP, OpenFabric, MPLS, multicast | the **Protocols** page shows whatever each running daemon reports; neighbors raise events and appear as links |
| Capacity | interface load against link speed, peaks, errors |

Not covered: multiple OSPF instances (`ospfd -n`), OSPFv3 loopbacks of routers in other areas, and writing configuration back to FRR (the revert plan is read-only).

## Features

Graph with animated traffic, reachability, links, protocols and capacity pages, shortest paths, traceroute, route explorer with route history, incidents, replay, compare two moments, "what changed" per router or link, troubleshooting hints, config history with a baseline, drift alerts and a revert plan, markdown reports, and a fleet page that lists other nodes. Press `/` to search, `?` for shortcuts.

## Alerts

Events of the types in `ALERT_TYPES` (default: link, node, daemon, BFD, neighbor, BGP prefix drop, config drift) at or above `ALERT_MIN_SEVERITY` go to any of:

| Channel | Settings |
| --- | --- |
| Slack, Teams, Mattermost | `ALERT_WEBHOOK` |
| PagerDuty | `ALERT_PAGERDUTY_KEY` |
| Email | `ALERT_SMTP`, `ALERT_EMAIL_FROM`, `ALERT_EMAIL_TO`, `ALERT_SMTP_USER`, `ALERT_SMTP_PASSWORD` |

`-bgp-prefix-drop-pct` sets how large a loss of received prefixes counts as a drop.

## Access

`AUTH_TOKEN` is required on every API call (the dashboard asks once). `READ_TOKEN` additionally allows read-only access: it cannot set a baseline or run traceroute. Put the dashboard behind your own proxy for SSO.

`PEERS=http://a:8080,http://b:8080` (with `PEER_TOKEN` if they need one) fills the **Fleet** page with one card per node.

## Configuration

Flags or environment variables; see `agent -h`. Common: `VTY_SOCKET`, `HISTORY_DB` (persist history), `INTERVAL`, `SLOW_EVERY`. Tables above 20,000 routes refresh every `SLOW_EVERY` polls.

## API

`/api/v1/` `topology` · `stream` (SSE) · `nodes/{id}` · `links/history` · `path` · `reachability` · `protocols` · `capacity` · `hints` · `fleet` · `events` (`q=` searches) · `incidents` · `vrfs` · `routes` · `routes/lookup` · `changes` · `trace` · `report` · `replay/frames` · `replay/at` · `config/versions` · `config/diff` · `config/baseline`

## Test

```bash
go test ./...
cd dashboard && npm run test:e2e                                       # PW_CHANNEL=chrome to use installed Chrome
FRR_IMAGE=quay.io/frrouting/frr:9.1.0 go test -tags integration ./test/integration   # real FRR in Docker
```
