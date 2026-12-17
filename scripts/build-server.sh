#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ASSETS_DIR="${ROOT_DIR}/internal/server/agentbin/assets"
OUT_DIR="${ROOT_DIR}/bin"

mkdir -p "${ASSETS_DIR}" "${OUT_DIR}"

echo "[1/4] Building IBM Carbon React web console..."
npm --prefix "${ROOT_DIR}/web" run build

echo "[2/4] Building Windows amd64 agent binary..."
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" \
  -o "${ASSETS_DIR}/rmm-agent-windows-amd64.exe" \
  "${ROOT_DIR}/cmd/rmm-agent"

echo "[3/4] Building Linux amd64 agent binary..."
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" \
  -o "${ASSETS_DIR}/rmm-agent-linux-amd64" \
  "${ROOT_DIR}/cmd/rmm-agent"

echo "[4/4] Building rmm-server with embedded web console and matching agent binaries..."
CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" \
  -o "${OUT_DIR}/rmm-server" \
  "${ROOT_DIR}/cmd/rmm-server"

echo "Done: ${OUT_DIR}/rmm-server (with embedded Windows & Linux agents)"
