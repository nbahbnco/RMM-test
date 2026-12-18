#!/usr/bin/env bash
# Build an isolated RMMRustDesk Windows MSI sidecar fork (AGPL-3.0) and stage it into
# internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi for embedding into rmm-server.
#
# Prerequisites (run on a Windows build host / VM with MSYS2 or Git Bash):
#   - git, python3, cargo/rustup, flutter, vcpkg (VCPKG_ROOT set), WiX Toolset
#   <env> RUSTDESK_TAG        upstream rustdesk tag to fork (default 1.5.3)
#         RUSTDESK_HWCODEC    1 = build with --hwcodec --vram (default),
#                             0 = software codecs only (skips vcpkg install)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
RUSTDESK_TAG="${RUSTDESK_TAG:-1.5.3}"
WORK_DIR="${WORK_DIR:-${REPO_ROOT}/.cache/rustdesk-fork-${RUSTDESK_TAG}}"
OUT_MSI="${REPO_ROOT}/internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi"

for tool in git python3 cargo flutter; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    echo "error: required build tool '${tool}' not found in PATH" >&2
    exit 1
  fi
done

if [[ ! -d "${WORK_DIR}/.git" ]]; then
  echo "[1/4] Cloning rustdesk/rustdesk tag ${RUSTDESK_TAG} into ${WORK_DIR}..."
  mkdir -p "$(dirname "${WORK_DIR}")"
  git clone --depth 1 --branch "${RUSTDESK_TAG}" --recurse-submodules \
    https://github.com/rustdesk/rustdesk.git "${WORK_DIR}"
else
  echo "[1/4] Reusing existing checkout in ${WORK_DIR}"
fi

echo "[2/4] Applying RMMRustDesk sidecar isolation patch..."
python3 "${SCRIPT_DIR}/apply-rmm-sidecar.py" --src "${WORK_DIR}"

echo "[3/4] Building Windows release binary and MSI..."
(
  cd "${WORK_DIR}"
  if [ "${RUSTDESK_HWCODEC:-1}" = "1" ]; then
    # Full manifest install (build.py at tag 1.5.3 has no --vcpkg flag).
    VCPKG_DEFAULT_TRIPLET=x64-windows-static vcpkg install
    python3 build.py --flutter --hwcodec --vram
  else
    # RUSTDESK_HWCODEC=0 (test releases): software codecs only. FFmpeg/mfx
    # are exclusively consumed by --hwcodec, so strip them from the manifest
    # to skip the multi-hour FFmpeg source build; opus/libvpx/libyuv/aom
    # are still required by the base build (e.g. magnum-opus).
    python3 -c '
import json
with open("vcpkg.json") as f:
    m = json.load(f)
m["dependencies"] = [d for d in m["dependencies"] if d.get("name") not in ("ffmpeg", "mfx-dispatch")]
with open("vcpkg.json", "w") as f:
    json.dump(m, f, indent=2)
'
    VCPKG_DEFAULT_TRIPLET=x64-windows-static vcpkg install
    python3 build.py --flutter
  fi
)

BUILT_MSI="$(find "${WORK_DIR}" -maxdepth 4 -type f -name '*.msi' | head -n 1 || true)"
if [[ -z "${BUILT_MSI}" || ! -s "${BUILT_MSI}" ]]; then
  echo "error: no .msi artifact produced under ${WORK_DIR}; verify WiX packaging in build.py" >&2
  exit 1
fi

echo "[4/4] Staging isolated sidecar MSI -> ${OUT_MSI}"
mkdir -p "$(dirname "${OUT_MSI}")"
cp -f "${BUILT_MSI}" "${OUT_MSI}"
sha256sum "${OUT_MSI}"
echo "Done. Now run ./scripts/build-server.sh to embed the isolated sidecar MSI into bin/rmm-server."
