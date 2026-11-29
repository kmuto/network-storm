#!/bin/sh
set -eu

iface="${SIM_PING_IFACE:-eno1}"
net="${SIM_PING_NET:-10.0.0.0/22}"
csv="${SIM_PING_CSV:-delays_test_10.csv}"

if [ ! -f "$csv" ]; then
  echo "CSV file not found: $csv" >&2
  exit 1
fi

exec python3 /work/ping/sim_ping.py --iface "$iface" --net "$net" --csv "$csv"
