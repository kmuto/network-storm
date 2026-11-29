#!/bin/sh
set -eu

iface="${SNMPSTORM_IFACE:-eno1}"
csv="${SNMPSTORM_CSV:-snmp_config_test_10.csv}"
port="${SNMPSTORM_PORT:-1611}"

if [ ! -f "$csv" ]; then
  echo "CSV file not found: $csv" >&2
  exit 1
fi

awk -F, 'NR>1 && $1 != "" {print $1 "," $3}' "$csv" | while IFS=, read -r ip delay; do
  delay="${delay:-0}"

  if [ "$delay" -lt 0 ]; then
    if ip addr show dev "$iface" | grep -q " $ip/32"; then
      ip addr del "$ip/32" dev "$iface" || true
    fi
    ip route del local "$ip/32" dev lo 2>/dev/null || true
    continue
  fi

  # SNMP受信のためにローカル配送ルートを作る。
  # /32アドレスをIFへ付与するとカーネルのICMP応答が有効になり、sim-pingと干渉するため避ける。
  ip route replace local "$ip/32" dev lo || true
  if ip addr show dev "$iface" | grep -q " $ip/32"; then
    ip addr del "$ip/32" dev "$iface" || true
  fi
done

exec /usr/local/bin/snmpstorm --iface "$iface" --csv "$csv" --port "$port"
