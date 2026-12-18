#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ASSETS_DIR="${ROOT_DIR}/internal/server/agentbin/assets"
OUT_DIR="${ROOT_DIR}/bin"

mkdir -p "${ASSETS_DIR}" "${OUT_DIR}"

BUNDLE_RUSTDESK="${BUNDLE_RUSTDESK:-1}"
RUSTDESK_VERSION="${RUSTDESK_VERSION:-1.5.3}"
if [[ "${RUSTDESK_VERSION}" == "1.5.3" ]]; then
  RUSTDESK_SHA256="${RUSTDESK_SHA256:-27f6bfb48a93d524860dd7f4a79e349be14b6dc71295746cf132a060ba4869c8}"
fi
RUSTDESK_URL="https://github.com/rustdesk/rustdesk/releases/download/${RUSTDESK_VERSION}/rustdesk-${RUSTDESK_VERSION}-x86_64.msi"

echo "[1/6] Building IBM Carbon React web console..."
npm --prefix "${ROOT_DIR}/web" run build

echo "[2/6] Staging bundled RustDesk Windows MSI..."
if [[ -s "${ASSETS_DIR}/rmm-rustdesk-windows-amd64.msi" ]]; then
  echo "  Using staged isolated sidecar fork: ${ASSETS_DIR}/rmm-rustdesk-windows-amd64.msi"
elif [[ -s "${ASSETS_DIR}/rustdesk-windows-amd64.msi" ]]; then
  echo "  Using cached RustDesk MSI: ${ASSETS_DIR}/rustdesk-windows-amd64.msi"
elif [[ "${BUNDLE_RUSTDESK}" == "1" ]]; then
  echo "  Downloading RustDesk ${RUSTDESK_VERSION} Windows MSI..."
  tmp_msi="${ASSETS_DIR}/rustdesk-windows-amd64.msi.part"
  curl -fsSL "${RUSTDESK_URL}" -o "${tmp_msi}"
  if [[ -n "${RUSTDESK_SHA256:-}" ]]; then
    echo "${RUSTDESK_SHA256}  ${tmp_msi}" | sha256sum -c -
  fi
  mv "${tmp_msi}" "${ASSETS_DIR}/rustdesk-windows-amd64.msi"
else
  echo "  Skipping RustDesk MSI bundling (BUNDLE_RUSTDESK=${BUNDLE_RUSTDESK})"
fi

echo "[3/6] Building Windows amd64 agent binary..."
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" \
  -o "${ASSETS_DIR}/rmm-agent-windows-amd64.exe" \
  "${ROOT_DIR}/cmd/rmm-agent"

echo "[4/6] Building Windows arm64 agent binary..."
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" \
  -o "${ASSETS_DIR}/rmm-agent-windows-arm64.exe" \
  "${ROOT_DIR}/cmd/rmm-agent"

echo "[5/6] Building Linux amd64 agent binary..."
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" \
  -o "${ASSETS_DIR}/rmm-agent-linux-amd64" \
  "${ROOT_DIR}/cmd/rmm-agent"

echo "[6/6] Building rmm-server with embedded web console, RustDesk MSI, and matching agent binaries..."
CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" \
  -o "${OUT_DIR}/rmm-server" \
  "${ROOT_DIR}/cmd/rmm-server"

echo "Done: ${OUT_DIR}/rmm-server (with embedded web console, RustDesk MSI, and Windows/Linux agents)"
