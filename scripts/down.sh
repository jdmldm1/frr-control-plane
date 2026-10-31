#!/usr/bin/env bash
# Delete the kind cluster and the per-link Docker networks.
source "$(dirname "$0")/lib.sh"
kind delete cluster --name "$CLUSTER"
for net in frr-ab frr-ad frr-bc frr-cd frr-bd frr-ac; do docker network rm "$net" 2>/dev/null || true; done
