#!/usr/bin/env bash
# Build the x64 Windows MSI installer (rmm-agent-windows-amd64.msi) from installer/wix/rmm-agent.wxs.
#
# Uses local `wixl` if installed; otherwise builds via a cached tiny Alpine 3.21 + msitools Docker image.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ASSETS_DIR="${ROOT_DIR}/internal/server/agentbin/assets"
OUT_DIR="${ROOT_DIR}/bin"
WXS_FILE="${ROOT_DIR}/installer/wix/rmm-agent.wxs"
OUT_MSI="${OUT_DIR}/rmm-agent-windows-amd64.msi"
STAGED_MSI="${ASSETS_DIR}/rmm-agent-windows-amd64.msi"
WIXL_IMAGE="${WIXL_IMAGE:-rmm-wixl-builder:alpine3.21}"

mkdir -p "${ASSETS_DIR}" "${OUT_DIR}"

# Extract AgentVersion from internal/agent/config/config.go (e.g. 0.6.0 -> 0.6.0.0)
AGENT_VER="$(sed -n 's/^const AgentVersion = "\([0-9.]*\)"/\1/p' "${ROOT_DIR}/internal/agent/config/config.go" | head -n 1)"
if [[ -z "${AGENT_VER}" ]]; then
  AGENT_VER="0.6.0"
fi
MSI_VERSION="${AGENT_VER}.0"

# Ensure Windows agent executable is built
AGENT_EXE="${ASSETS_DIR}/rmm-agent-windows-amd64.exe"
if [[ ! -s "${AGENT_EXE}" || "${FORCE_AGENT_BUILD:-0}" == "1" ]]; then
  echo "[msi 1/3] Building Windows amd64 rmm-agent.exe (v${AGENT_VER})..."
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
    go build -trimpath -ldflags="-s -w" \
    -o "${AGENT_EXE}" \
    "${ROOT_DIR}/cmd/rmm-agent"
else
  echo "[msi 1/3] Using staged Windows agent: ${AGENT_EXE}"
fi

# Detect optional bundled RustDesk MSI (prefer isolated RMMRustDesk sidecar fork)
WIXL_ARGS=(
  -a x64
  -D "Version=${MSI_VERSION}"
  -D "AgentExe=internal/server/agentbin/assets/rmm-agent-windows-amd64.exe"
)
if [[ -s "${ASSETS_DIR}/rmm-rustdesk-windows-amd64.msi" ]]; then
  echo "[msi 2/3] Embedding isolated sidecar fork: rmm-rustdesk-windows-amd64.msi"
  WIXL_ARGS+=(
    -D "RustDeskMSI=internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi"
    -D "RustDeskMSIName=rmm-rustdesk-bundle.msi"
  )
elif [[ -s "${ASSETS_DIR}/rustdesk-windows-amd64.msi" ]]; then
  echo "[msi 2/3] Embedding bundled RustDesk MSI: rustdesk-windows-amd64.msi"
  WIXL_ARGS+=(
    -D "RustDeskMSI=internal/server/agentbin/assets/rustdesk-windows-amd64.msi"
    -D "RustDeskMSIName=rustdesk-bundle.msi"
  )
else
  echo "[msi 2/3] Building agent-only MSI (no staged RustDesk MSI found; agent will download on startup if server bundles one)"
fi

echo "[msi 3/3] Compiling WiX installer -> ${OUT_MSI} (v${MSI_VERSION})..."
if command -v wixl >/dev/null 2>&1; then
  (
    cd "${ROOT_DIR}"
    wixl -v "${WIXL_ARGS[@]}" -o "${OUT_MSI}" "installer/wix/rmm-agent.wxs"
  )
elif command -v docker >/dev/null 2>&1; then
  if ! docker image inspect "${WIXL_IMAGE}" >/dev/null 2>&1; then
    echo "  Building local cached WiX builder image (${WIXL_IMAGE})..."
    docker build -t "${WIXL_IMAGE}" - <<'EOF'
FROM alpine:3.21
RUN apk add --no-cache msitools
WORKDIR /src
EOF
  fi
  docker run --rm \
    --user "$(id -u):$(id -g)" \
    -v "${ROOT_DIR}:/src" \
    -w /src \
    "${WIXL_IMAGE}" \
    wixl -v "${WIXL_ARGS[@]}" -o "bin/rmm-agent-windows-amd64.msi" "installer/wix/rmm-agent.wxs"
else
  echo "error: neither 'wixl' (msitools) nor 'docker' is available to build the WiX MSI" >&2
  exit 1
fi

cp -f "${OUT_MSI}" "${STAGED_MSI}"
sha256sum "${OUT_MSI}"
ls -lh "${OUT_MSI}"
echo "Done: ${OUT_MSI} (also staged to ${STAGED_MSI})"
