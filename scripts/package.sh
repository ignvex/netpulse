#!/usr/bin/env bash
set -euo pipefail

# ==============================================================================
# NetPulse Local / CI Cross-Compilation & Release Packaging Script
# Output: release/netpulse-linux-amd64.tar.gz (+ release/install.sh)
# Target VPS never installs Go or Node/pnpm toolchains.
# ==============================================================================

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd)"
RELEASE_DIR="${REPO_ROOT}/release"
ARCHIVE_NAME="netpulse-linux-amd64.tar.gz"
STAGE_DIR="$(mktemp -d)"

cleanup() {
  rm -rf "${STAGE_DIR}"
}
trap cleanup EXIT

echo "==> [1/4] Building frontend static assets (TypeScript + CSS3 + Vite via pnpm)..."
pnpm --dir "${REPO_ROOT}/web" run build

echo "==> [2/4] Running Go vet & unit tests..."
(
  cd "${REPO_ROOT}"
  go vet ./...
  go test -race ./...
)

echo "==> [3/4] Cross-compiling static Go binary (linux/amd64, CGO_ENABLED=0, stripped)..."
(
  cd "${REPO_ROOT}"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w -buildid=" \
    -o "${STAGE_DIR}/netpulse" \
    ./cmd/netpulse
)

chmod 0755 "${STAGE_DIR}/netpulse"
install -m 0644 "${REPO_ROOT}/deployments/netpulse.service" "${STAGE_DIR}/netpulse.service"
install -m 0644 "${REPO_ROOT}/deployments/Caddyfile.snippet" "${STAGE_DIR}/Caddyfile.snippet"
install -m 0755 "${REPO_ROOT}/scripts/install.sh" "${STAGE_DIR}/install.sh"

echo "==> [4/4] Creating release bundle ${RELEASE_DIR}/${ARCHIVE_NAME}..."
mkdir -p "${RELEASE_DIR}"
tar --owner=0 --group=0 -czf "${RELEASE_DIR}/${ARCHIVE_NAME}" -C "${STAGE_DIR}" \
  netpulse \
  netpulse.service \
  Caddyfile.snippet \
  install.sh

install -m 0755 "${REPO_ROOT}/scripts/install.sh" "${RELEASE_DIR}/install.sh"
cp -f "${RELEASE_DIR}/install.sh" "${RELEASE_DIR}/install-netpulse.sh"
chmod 0755 "${RELEASE_DIR}/install-netpulse.sh"

(
  cd "${RELEASE_DIR}"
  sha256sum "${ARCHIVE_NAME}" install.sh > SHA256SUMS
)

BIN_SIZE="$(du -h "${STAGE_DIR}/netpulse" | awk '{print $1}')"
TAR_SIZE="$(du -h "${RELEASE_DIR}/${ARCHIVE_NAME}" | awk '{print $1}')"

echo "----------------------------------------------------------------------"
echo "Build complete!"
echo "  Static binary size : ${BIN_SIZE}"
echo "  Tarball archive    : ${RELEASE_DIR}/${ARCHIVE_NAME} (${TAR_SIZE})"
echo "  VPS installer      : ${RELEASE_DIR}/install.sh"
echo ""
echo "Deploy to VPS:"
echo "  scp ${RELEASE_DIR}/${ARCHIVE_NAME} ${RELEASE_DIR}/install.sh root@<vps-ip>:/root/"
echo "  ssh root@<vps-ip> 'bash /root/install.sh'"
echo "----------------------------------------------------------------------"
