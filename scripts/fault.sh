#!/usr/bin/env bash
# Fault injection for the kind lab. Nodes are a (control-plane), b (worker), c (worker2), d (worker3).
#
#   scripts/fault.sh down  a b            link down (interface down on both ends)
#   scripts/fault.sh up    a b            bring it back
#   scripts/fault.sh delay a b 100ms [10ms]   add latency (+jitter) on a's side: affects a -> b only
#   scripts/fault.sh loss  a b 10%        packet loss on a's side: affects a -> b only
#   scripts/fault.sh clear a b            remove impairments on both ends and bring the link up
#   scripts/fault.sh stop-frr b           stop FRR daemons on a node (start-frr to restore)
#   scripts/fault.sh status               show interfaces and qdiscs on every node
source "$(dirname "$0")/lib.sh"

cmd=${1:-help}
case "$cmd" in
  down | up)
    sn=$(subnet "$2" "$3")
    for n in "$2" "$3"; do
      dev=$(iface "$n" "$sn")
      docker exec "$(node "$n")" ip link set dev "$dev" "$cmd"
      echo "$(node "$n") $dev $cmd"
    done
    ;;
  delay | loss)
    sn=$(subnet "$2" "$3")
    dev=$(iface "$2" "$sn")
    if [ "$cmd" = delay ]; then args="delay $4 ${5:-}"; else args="loss $4"; fi
    docker exec "$(node "$2")" tc qdisc replace dev "$dev" root netem $args
    echo "$(node "$2") $dev netem $args"
    ;;
  clear)
    sn=$(subnet "$2" "$3")
    for n in "$2" "$3"; do
      dev=$(iface "$n" "$sn")
      docker exec "$(node "$n")" sh -c "tc qdisc del dev $dev root 2>/dev/null; ip link set dev $dev up"
      echo "$(node "$n") $dev cleared"
    done
    ;;
  stop-frr | start-frr)
    kubectl -n "$NS" exec "$(frrpod "$2")" -c frr -- /usr/lib/frr/frrinit.sh "${cmd%-frr}"
    ;;
  status)
    for n in a b c d; do
      echo "== $(node $n)"
      docker exec "$(node $n)" sh -c "ip -br -4 addr show | grep 10\.10\.; tc qdisc show | grep netem || true"
    done
    ;;
  *) sed -n '2,12p' "$0"; exit 1 ;;
esac
