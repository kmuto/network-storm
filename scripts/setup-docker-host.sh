#!/bin/sh
set -eu

usage() {
  cat <<'EOF'
Usage: scripts/setup-docker-host.sh [--download-only] [--network-only] [--sysctl-only] [--teardown]

  --download-only  Download sabapingd/sabatrafficd binaries into ./binary only
  --network-only   Create/update macvlan-shim only
  --sysctl-only    Apply sysctl only
  --teardown       Stop containers, remove macvlan-shim, and restore sysctl

No option runs all setup steps.
EOF
}

download_only=false
network_only=false
sysctl_only=false
teardown=false

while [ "$#" -gt 0 ]; do
  case "$1" in
    --download-only) download_only=true ;;
    --network-only) network_only=true ;;
    --sysctl-only) sysctl_only=true ;;
    --teardown) teardown=true ;;
    -h|--help) usage; exit 0 ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
  shift
done

selected_modes=0
[ "$download_only" = true ] && selected_modes=$((selected_modes + 1))
[ "$network_only" = true ] && selected_modes=$((selected_modes + 1))
[ "$sysctl_only" = true ] && selected_modes=$((selected_modes + 1))
[ "$teardown" = true ] && selected_modes=$((selected_modes + 1))
if [ "$selected_modes" -gt 1 ]; then
  echo "Only one mode option can be specified at a time" >&2
  exit 1
fi

repo_root="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
binary_dir="$repo_root/binary"
env_file="$repo_root/.env"

if [ -f "$env_file" ]; then
  # shellcheck disable=SC1090
  set -a; . "$env_file"; set +a
fi

arch="$(uname -m)"
case "$arch" in
  x86_64) asset_arch="amd64" ;;
  aarch64|arm64) asset_arch="arm64" ;;
  *)
    echo "Unsupported architecture: $arch (supported: x86_64/aarch64)" >&2
    exit 1
    ;;
esac

download_binary() {
  tool="$1"
  url="https://github.com/mackerelio-labs/${tool}/releases/latest/download/${tool}_linux_${asset_arch}.zip"
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "$tmpdir"' EXIT INT TERM

  echo "Downloading ${tool} from ${url}"
  curl -fL "$url" -o "$tmpdir/${tool}.zip"

  python3 - "$tmpdir/${tool}.zip" "$tmpdir" "$tool" <<'PY'
import pathlib
import sys
import zipfile

zip_path = pathlib.Path(sys.argv[1])
extract_dir = pathlib.Path(sys.argv[2])
target_name = sys.argv[3]

with zipfile.ZipFile(zip_path) as zf:
    candidate = None
    for name in zf.namelist():
        p = pathlib.Path(name)
        if p.name == target_name:
            candidate = name
            break
    if candidate is None:
        raise SystemExit(f"binary '{target_name}' not found in archive")
    zf.extract(candidate, extract_dir)
    extracted = extract_dir / candidate
    out = extract_dir / target_name
    if extracted != out:
        out.write_bytes(extracted.read_bytes())
PY

  install -m 0755 "$tmpdir/$tool" "$binary_dir/$tool"
  rm -rf "$tmpdir"
  trap - EXIT INT TERM
  echo "Installed $binary_dir/$tool"
}

setup_download() {
  mkdir -p "$binary_dir"
  download_binary "sabapingd"
  download_binary "sabatrafficd"
}

setup_network() {
  parent_iface="${MACVLAN_PARENT_IFACE:-eno1}"
  shim_name="${MACVLAN_SHIM_NAME:-macvlan-shim}"
  shim_ip="${SIMULATOR_HOST_IP:-192.168.1.253}"
  subnet_cidr="${MACVLAN_SUBNET:-192.168.1.0/24}"

  echo "Setting up $shim_name (parent=$parent_iface, ip=${shim_ip}/32, route=$subnet_cidr)"

  if ! ip link show "$shim_name" >/dev/null 2>&1; then
    sudo ip link add "$shim_name" link "$parent_iface" type macvlan mode bridge
  fi
  sudo ip addr replace "${shim_ip}/32" dev "$shim_name"
  sudo ip link set "$shim_name" up
  sudo ip route replace "$subnet_cidr" dev "$shim_name"
}

setup_sysctl() {
  echo "Applying sysctl net.ipv4.icmp_echo_ignore_all=1"
  sudo sysctl -w net.ipv4.icmp_echo_ignore_all=1
}

teardown_all() {
  shim_name="${MACVLAN_SHIM_NAME:-macvlan-shim}"
  subnet_cidr="${MACVLAN_SUBNET:-192.168.1.0/24}"

  echo "Stopping docker compose services"
  docker compose -f "$repo_root/docker-compose.yml" stop sim-ping snmpstorm ping-client sabapingd-client sabatrafficd-client || true

  echo "Removing $shim_name route/link if present"
  sudo -A ip route del "$subnet_cidr" dev "$shim_name" 2>/dev/null || true
  sudo -A ip link delete "$shim_name" 2>/dev/null || true

  echo "Restoring sysctl net.ipv4.icmp_echo_ignore_all=0"
  sudo -A sysctl -w net.ipv4.icmp_echo_ignore_all=0
}

if [ "$download_only" = true ]; then
  setup_download
elif [ "$network_only" = true ]; then
  setup_network
elif [ "$sysctl_only" = true ]; then
  setup_sysctl
elif [ "$teardown" = true ]; then
  teardown_all
else
  setup_download
  setup_network
  setup_sysctl
fi

echo "Done."
