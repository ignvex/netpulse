#!/usr/bin/env bash
set -euo pipefail

# ==============================================================================
# NetPulse Local / CI Cross-Compilation & Release Packaging Script
# Output:
#   release/netpulse-linux-amd64.tar.gz
#   release/netpulse-linux-amd64
#   release/netpulse.sh
#   release/SHA256SUMS
# Target VPS never installs Go or Node/pnpm toolchains.
# ==============================================================================

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd)"
RELEASE_DIR="${REPO_ROOT}/release"
ARCHIVE_NAME="netpulse-linux-amd64.tar.gz"
BIN_ASSET_NAME="netpulse-linux-amd64"
STAGE_DIR="$(mktemp -d)"

VERSION="${VERSION:-$(git -C "${REPO_ROOT}" describe --tags --always --dirty 2>/dev/null || echo dev)}"
COMMIT="${COMMIT:-$(git -C "${REPO_ROOT}" rev-parse --short HEAD 2>/dev/null || echo none)}"
DATE="${DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
LDFLAGS="-s -w -buildid= -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildTime=${DATE}"

cleanup() {
  rm -rf "${STAGE_DIR}"
}
trap cleanup EXIT

echo "==> [1/5] Verifying shell scripts & embedded templates..."
bash -n "${REPO_ROOT}/netpulse.sh"
bash -n "${REPO_ROOT}/scripts/embed.sh"
bash "${REPO_ROOT}/scripts/embed.sh" --check

echo "==> [2/5] Building frontend static assets (TypeScript + CSS3 + Vite via pnpm)..."
pnpm --dir "${REPO_ROOT}/web" run build
touch "${REPO_ROOT}/internal/ui/dist/.gitkeep"

echo "==> [3/5] Running Go vet & race unit tests..."
(
  cd "${REPO_ROOT}"
  go vet ./...
  go test -race ./...
)

echo "==> [4/5] Cross-compiling static Go binary (linux/amd64, CGO_ENABLED=0, version=${VERSION})..."
(
  cd "${REPO_ROOT}"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="${LDFLAGS}" \
    -o "${STAGE_DIR}/netpulse" \
    ./cmd/netpulse
)

grep -qa "assets/" "${STAGE_DIR}/netpulse" || {
  echo "ERROR: Frontend bundle (assets/) was not embedded into netpulse binary." >&2
  exit 1
}

chmod 0755 "${STAGE_DIR}/netpulse"
install -m 0644 "${REPO_ROOT}/deployments/netpulse.service" "${STAGE_DIR}/netpulse.service"
install -m 0644 "${REPO_ROOT}/deployments/Caddyfile.snippet" "${STAGE_DIR}/Caddyfile.snippet"
install -m 0755 "${REPO_ROOT}/netpulse.sh" "${STAGE_DIR}/netpulse.sh"

echo "==> [5/5] Creating release bundle in ${RELEASE_DIR}..."
rm -rf "${RELEASE_DIR}"
mkdir -p "${RELEASE_DIR}"
tar --owner=0 --group=0 -czf "${RELEASE_DIR}/${ARCHIVE_NAME}" -C "${STAGE_DIR}" \
  netpulse \
  netpulse.sh \
  netpulse.service \
  Caddyfile.snippet

install -m 0755 "${STAGE_DIR}/netpulse" "${RELEASE_DIR}/${BIN_ASSET_NAME}"
install -m 0755 "${REPO_ROOT}/netpulse.sh" "${RELEASE_DIR}/netpulse.sh"

(
  cd "${RELEASE_DIR}"
  sha256sum "${ARCHIVE_NAME}" "${BIN_ASSET_NAME}" netpulse.sh > SHA256SUMS
)

BIN_SIZE="$(du -h "${STAGE_DIR}/netpulse" | awk '{print $1}')"
TAR_SIZE="$(du -h "${RELEASE_DIR}/${ARCHIVE_NAME}" | awk '{print $1}')"

echo "----------------------------------------------------------------------"
echo "Build complete! (${VERSION})"
echo "  Static binary size : ${BIN_SIZE} (${RELEASE_DIR}/${BIN_ASSET_NAME})"
echo "  Tarball archive    : ${RELEASE_DIR}/${ARCHIVE_NAME} (${TAR_SIZE})"
echo "  All-in-one script  : ${RELEASE_DIR}/netpulse.sh"
echo ""
echo "One-click install / update from GitHub Releases:"
echo "  curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- install"
echo "  curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- update"
echo "----------------------------------------------------------------------"
