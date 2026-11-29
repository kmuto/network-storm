#!/bin/sh
set -eu

saba_bin="${SABA_BIN:-}"
saba_config="${SABA_CONFIG:-}"
sim_ping_net="${SIM_PING_NET:-}"
simulator_host_ip="${SIMULATOR_HOST_IP:-}"
mackerel_apikey="${MACKEREL_APIKEY:-}"

if [ -z "$saba_bin" ] || [ -z "$saba_config" ]; then
  echo "SABA_BIN and SABA_CONFIG are required." >&2
  exit 1
fi

if [ ! -x "$saba_bin" ]; then
  echo "Executable not found: $saba_bin" >&2
  exit 1
fi

if [ ! -f "$saba_config" ]; then
  echo "Config file not found: $saba_config" >&2
  exit 1
fi

if [ -n "$sim_ping_net" ] && [ -n "$simulator_host_ip" ]; then
  ip route replace "$sim_ping_net" via "$simulator_host_ip"
fi

resolved_config="$saba_config"
if [ -n "$mackerel_apikey" ]; then
  resolved_config="/tmp/saba-config.yml"
  awk -v key="$mackerel_apikey" '
    BEGIN { replaced = 0 }
    /^x-api-key:[[:space:]]*/ { print "x-api-key: " key; replaced = 1; next }
    { print }
    END { if (!replaced) print "x-api-key: " key }
  ' "$saba_config" > "$resolved_config"
fi

exec "$saba_bin" -config "$resolved_config"
