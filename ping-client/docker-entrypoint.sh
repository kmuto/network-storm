#!/bin/sh
set -eu

sim_ping_net="${SIM_PING_NET:-10.0.0.0/22}"
simulator_host_ip="${SIMULATOR_HOST_IP:-192.168.1.1}"

ip route replace "$sim_ping_net" via "$simulator_host_ip"
exec sleep infinity
