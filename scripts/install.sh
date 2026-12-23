#!/usr/bin/env bash
set -euo pipefail

# ==============================================================================
# NetPulse VPS One-Click Install / Atomic Upgrade Script
# Designed to run from /root (e.g. `bash /root/install.sh`), while strictly
# isolating binary to /usr/local/bin/netpulse (0755) and WorkingDirectory=/.
# ==============================================================================

if [[ "$(id -u)" -ne 0 ]]; then
  echo "ERROR: Please execute this installer as root (e.g. sudo bash /root/install.sh)." >&2
  exit 1
fi

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
ARCHIVE_ARG="${1:-}"
BIN_DEST="/usr/local/bin/netpulse"
UNIT_DEST="/etc/systemd/system/netpulse.service"
HEALTH_URL="http://127.0.0.1:9001/api/v1/echo"

# Locate netpulse-linux-amd64.tar.gz before switching cwd away from /root
ARCHIVE_PATH=""
if [[ -n "${ARCHIVE_ARG}" && -f "${ARCHIVE_ARG}" ]]; then
  ARCHIVE_PATH="$(realpath "${ARCHIVE_ARG}")"
elif [[ -f "${SCRIPT_DIR}/netpulse-linux-amd64.tar.gz" ]]; then
  ARCHIVE_PATH="${SCRIPT_DIR}/netpulse-linux-amd64.tar.gz"
elif [[ -f "/root/netpulse-linux-amd64.tar.gz" ]]; then
  ARCHIVE_PATH="/root/netpulse-linux-amd64.tar.gz"
fi

# Immediately leave /root so no child process inherits /root as working directory
cd /

TMP_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

if [[ -n "${ARCHIVE_PATH}" ]]; then
  echo "==> [1/4] Extracting ${ARCHIVE_PATH}..."
  tar -xzf "${ARCHIVE_PATH}" -C "${TMP_DIR}"
elif [[ -f "${SCRIPT_DIR}/netpulse" ]]; then
  echo "==> [1/4] Using pre-extracted binary from ${SCRIPT_DIR}/netpulse..."
  cp -f "${SCRIPT_DIR}/netpulse" "${TMP_DIR}/netpulse"
else
  echo "ERROR: Cannot find netpulse-linux-amd64.tar.gz in ${SCRIPT_DIR} or /root." >&2
  exit 1
fi

if [[ ! -f "${TMP_DIR}/netpulse" ]]; then
  echo "ERROR: Extracted archive does not contain 'netpulse' binary." >&2
  exit 1
fi

echo "==> [2/4] Installing isolated binary to ${BIN_DEST} (root:root 0755)..."
install -o root -g root -m 0755 "${TMP_DIR}/netpulse" "${BIN_DEST}.new"
mv -f "${BIN_DEST}.new" "${BIN_DEST}"

echo "==> [3/4] Writing hardened systemd unit ${UNIT_DEST}..."
cat > "${UNIT_DEST}" <<'EOF'
[Unit]
Description=NetPulse Stateless Network & Protocol Diagnostic Console
Documentation=https://net.ignvex.cc
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/
ExecStart=/usr/local/bin/netpulse
Restart=on-failure
RestartSec=2s

Environment="LISTEN_ADDR=127.0.0.1:9001"
Environment="LOG_LEVEL=WARN"
Environment="GOMEMLIMIT=40MiB"
Environment="GOGC=50"

MemoryHigh=48M
MemoryMax=64M
MemorySwapMax=0

StandardOutput=null
StandardError=journal
SyslogIdentifier=netpulse

DynamicUser=yes
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectHostname=yes
ProtectClock=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
UMask=0077

[Install]
WantedBy=multi-user.target
EOF

chmod 0644 "${UNIT_DEST}"
chown root:root "${UNIT_DEST}"

echo "==> [4/4] Reloading systemd, starting netpulse, and running loopback health check..."
systemctl daemon-reload
systemctl enable netpulse.service
systemctl restart netpulse.service

HEALTH_OK=0
for _ in {1..12}; do
  if curl -fsS --max-time 2 "${HEALTH_URL}" >/dev/null 2>&1; then
    HEALTH_OK=1
    break
  fi
  sleep 0.5
done

if [[ "${HEALTH_OK}" -ne 1 ]]; then
  echo "ERROR: Health check failed on ${HEALTH_URL}. Recent journal logs:" >&2
  journalctl -u netpulse.service -n 30 --no-pager >&2 || true
  exit 1
fi

MEM_CURRENT="$(systemctl show -p MemoryCurrent --value netpulse.service 2>/dev/null || echo 'unknown')"
echo "----------------------------------------------------------------------"
echo "NetPulse installed and verified successfully!"
echo "  Binary path   : ${BIN_DEST}"
echo "  Systemd unit  : ${UNIT_DEST}"
echo "  Health check  : PASS (${HEALTH_URL})"
echo "  MemoryCurrent : ${MEM_CURRENT} bytes"
echo "----------------------------------------------------------------------"
