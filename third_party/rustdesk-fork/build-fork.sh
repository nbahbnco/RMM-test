#!/usr/bin/env bash
# Build an isolated RMMRustDesk Windows MSI sidecar fork (AGPL-3.0) and stage it into
# internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi for embedding into rmm-server.
#
# Prerequisites (run on a Windows build host / VM with MSYS2 or Git Bash):
#   - git, python3, cargo/rustup, flutter, vcpkg (VCPKG_ROOT set), WiX Toolset
#   <env> RUSTDESK_TAG        upstream rustdesk tag to fork (default 1.5.3)
#         RUSTDESK_HWCODEC    1 = build with --hwcodec --vram (default),
#                             0 = software codecs only (skips FFmpeg/mfx)
#         RUSTDESK_ARCH       x64 (default) | aarch64 (experimental cross-build;
#                             software codecs only, FFmpeg is ARM-excluded
#                             upstream)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
RUSTDESK_TAG="${RUSTDESK_TAG:-1.5.3}"
RUSTDESK_ARCH="${RUSTDESK_ARCH:-x64}"
WORK_DIR="${WORK_DIR:-${REPO_ROOT}/.cache/rustdesk-fork-${RUSTDESK_TAG}-${RUSTDESK_ARCH}}"

case "${RUSTDESK_ARCH}" in
  x64)
    VCPKG_TRIPLET=x64-windows-static
    OUT_MSI="${REPO_ROOT}/internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi"
    ;;
  aarch64)
    # Must run on a NATIVE ARM64 host: rustdesk's build.py additionally drives
    # Flutter, bindgen and WiX, all of which target the host architecture.
    # Neither uname -m nor PROCESSOR_ARCHITECTURE is reliable under Git Bash
    # on Windows ARM64 (x64 MSYS2 under emulation reports x86_64/AMD64); the
    # rustc host triple is the ground truth for what cargo will produce.
    rd_host="$(rustc -vV 2>/dev/null | sed -n 's/^host: //p')"
    case "$rd_host" in
      aarch64-*) ;;
      *)
        echo "error: RUSTDESK_ARCH=aarch64 requires a native ARM64 toolchain (rustc host = ${rd_host:-unknown})" >&2
        exit 1
        ;;
    esac
    VCPKG_TRIPLET=arm64-windows
    OUT_MSI="${REPO_ROOT}/internal/server/agentbin/assets/rmm-rustdesk-windows-arm64.msi"
    ;;
  *)
    echo "error: unsupported RUSTDESK_ARCH '${RUSTDESK_ARCH}' (x64 | aarch64)" >&2
    exit 1
    ;;
esac

for tool in git python3 cargo flutter; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    echo "error: required build tool '${tool}' not found in PATH" >&2
    exit 1
  fi
done

if [[ ! -d "${WORK_DIR}/.git" ]]; then
  echo "[1/5] Cloning rustdesk/rustdesk tag ${RUSTDESK_TAG} into ${WORK_DIR}..."
  mkdir -p "$(dirname "${WORK_DIR}")"
  git clone --depth 1 --branch "${RUSTDESK_TAG}" --recurse-submodules \
    https://github.com/rustdesk/rustdesk.git "${WORK_DIR}"
else
  echo "[1/5] Reusing existing checkout in ${WORK_DIR}"
fi

echo "[2/5] Applying RMMRustDesk sidecar isolation patch..."
python3 "${SCRIPT_DIR}/apply-rmm-sidecar.py" --src "${WORK_DIR}"

verify_vcpkg_headers() {
  # Modern vcpkg (2026-11+) stages built ports under packages/<port>_<triplet>/
  # but may not materialize the classic installed/<triplet>/ tree that Rust
  # build scripts (scrap, magnum-opus, ...) look up via VCPKG_ROOT. Assemble
  # it from packages/ when missing; vcpkg's per-port fixups already ran during
  # packaging, so the copy is faithful.
  local root="$VCPKG_POSIX"
  local inst="$root/installed/${VCPKG_TRIPLET}"
  if [ ! -d "$inst" ] && [ -d "$root/packages" ]; then
    echo "[deps] installed/${VCPKG_TRIPLET} absent; assembling from packages/"
    local pkgdir
    for pkgdir in "$root"/packages/*_"${VCPKG_TRIPLET}"; do
      [ -d "$pkgdir" ] || continue
      mkdir -p "$inst"
      cp -a "$pkgdir"/. "$inst"/
    done
  fi
  local inc="$inst/include"
  echo "[deps] triplet=${VCPKG_TRIPLET} header dir=${inc}"
  for h in opus/opus_multistream.h vpx/vp8.h aom/aom_encoder.h; do
    if [ ! -f "${inc}/${h}" ]; then
      echo "error: ${h} missing after vcpkg install" >&2
      "$VCPKG_CMD" version || true
      echo "--- MSYS view of ${VCPKG_POSIX} ---"
      ls -la "$VCPKG_POSIX" 2>&1 | head -25 || true
      echo "--- native view of C:\\vcpkg ---"
      cmd //c "dir $(cygpath -w "$VCPKG_POSIX" 2>/dev/null || echo 'C:\vcpkg')" 2>&1 | head -30 || true
      cmd //c "dir $(cygpath -w "$VCPKG_POSIX" 2>/dev/null || echo 'C:\vcpkg')\\installed" 2>&1 | head -15 || true
      "$VCPKG_CMD" list || true
      exit 1
    fi
  done
  echo "[deps] vcpkg headers OK"
}

echo "[3/5] Building Windows release binary and MSI (${RUSTDESK_ARCH})..."
(
  cd "${WORK_DIR}"
  # Modern vcpkg resolves its root from the executable's location, ignoring
  # VCPKG_ROOT — and the Rust build scripts read the VCPKG_ROOT *env*. Use the
  # vcpkg rooted at VCPKG_ROOT so installs and lookups agree.
  VCPKG_POSIX="${VCPKG_ROOT:-C:/vcpkg}"
  if command -v cygpath >/dev/null 2>&1; then
    VCPKG_POSIX="$(cygpath -u "${VCPKG_ROOT:-C:/vcpkg}")"
  fi
  VCPKG_CMD="vcpkg"
  if [ -x "${VCPKG_POSIX}/vcpkg" ] || [ -x "${VCPKG_POSIX}/vcpkg.exe" ]; then
    VCPKG_CMD="${VCPKG_POSIX}/vcpkg"
  else
    echo "warning: no vcpkg executable under VCPKG_ROOT (${VCPKG_POSIX}); using PATH vcpkg" >&2
  fi
  if [ "${RUSTDESK_ARCH}" = "aarch64" ]; then
    rustup target add aarch64-pc-windows-msvc
    export CARGO_BUILD_TARGET=aarch64-pc-windows-msvc
    # Upstream patches a few 3.44-only source/pubspec changes for the arm64
    # Flutter line (bridge.yml: apply_flutter_3.44_source_patches.sh).
    bash .github/patches/apply_flutter_3.44_source_patches.sh
  fi
  # flutter_rust_bridge codegen: build.py expects src/bridge_generated.rs and
  # flutter/lib/generated_bridge.dart to already exist — upstream generates
  # them out-of-band (rustdesk's bridge.yml). Pins mirror upstream's
  # bridge.yml for tag 1.5.3: frb_codegen 1.80.1 (crates.io) + cargo-expand.
  if ! command -v flutter_rust_bridge_codegen >/dev/null 2>&1; then
    cargo install cargo-expand --version 1.0.95 --locked
    cargo install flutter_rust_bridge_codegen --version 1.80.1 --features uuid --locked
  fi
  # Runner->github.com fetches are intermittently flaky (300s timeouts on
  # random deps); retry pub get and codegen a few times — the caches warm up
  # between attempts.
  pubget_ok=0
  for attempt in 1 2 3; do
    if ( cd flutter && flutter pub get ); then
      pubget_ok=1
      break
    fi
    echo "[pub] attempt ${attempt} failed; retrying in 20s" >&2
    sleep 20
  done
  [ "$pubget_ok" = "1" ] || { echo "error: flutter pub get failed after 3 attempts" >&2; exit 1; }
  # flutter_rust_bridge codegen reads cargo metadata, which fetches every
  # git dependency of the workspace.
  codegen_ok=0
  for attempt in 1 2 3; do
    if flutter_rust_bridge_codegen \
      --rust-input ./src/flutter_ffi.rs \
      --dart-output ./flutter/lib/generated_bridge.dart \
      --c-output ./flutter/macos/Runner/bridge_generated.h; then
      codegen_ok=1
      break
    fi
    echo "[codegen] attempt ${attempt} failed; retrying in 20s" >&2
    sleep 20
  done
  [ "$codegen_ok" = "1" ] || { echo "error: flutter_rust_bridge_codegen failed after 3 attempts" >&2; exit 1; }
  # build.py copies the virtual-display DLL from target/release/deps/, but
  # modern cargo puts cdylib artifacts only in target/release/. Pre-build the
  # crate and stage a copy where build.py looks for it (Windows only).
  case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*)
      if [ -d libs/virtual_display/dylib ] && [ ! -f target/release/deps/dylib_virtual_display.dll ]; then
        ( cd libs/virtual_display/dylib && cargo build --locked --release )
        if [ -f target/release/dylib_virtual_display.dll ]; then
          mkdir -p target/release/deps
          cp target/release/dylib_virtual_display.dll target/release/deps/
        fi
      fi
      ;;
  esac
  if [ "${RUSTDESK_HWCODEC:-1}" = "1" ]; then
    # Full manifest install (build.py at tag 1.5.3 has no --vcpkg flag).
    VCPKG_DEFAULT_TRIPLET="${VCPKG_TRIPLET}" "${VCPKG_CMD}" install
    verify_vcpkg_headers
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
    VCPKG_DEFAULT_TRIPLET="${VCPKG_TRIPLET}" "${VCPKG_CMD}" install
    verify_vcpkg_headers
    python3 build.py --flutter
  fi
)

echo "[4/5] Packaging MSI (WiX v4 solution, like upstream's 'Build msi' CI step)..."
(
  cd "${WORK_DIR}"
  # Upstream assembles the MSI payload dir by renaming the flutter Release
  # output to ./rustdesk, then runs preprocess.py to inject the $(var.*)
  # preprocessor variables into res/msi/Package/Includes.wxi.
  case "${RUSTDESK_ARCH}" in
    aarch64) win_arch=arm64; msi_platform=ARM64 ;;
    *)       win_arch=x64;   msi_platform=x64 ;;
  esac
  rm -rf rustdesk
  mv "flutter/build/windows/${win_arch}/runner/Release" rustdesk
  ( cd res/msi && python3 preprocess.py --arp -d ../../rustdesk )
  cd res/msi
  # bash cannot name env vars with parentheses; read them via printenv.
  vx86="$(printenv 'PROGRAMFILES(X86)' 2>/dev/null || echo 'C:/Program Files (x86)')"
  vswhere="$vx86/Microsoft Visual Studio/Installer/vswhere.exe"
  msbuild=""
  if [[ -f "$vswhere" ]]; then
    msbuild="$("$vswhere" -latest -products '*' -requires Microsoft.Component.MSBuild \
      -find 'MSBuild/**/Bin/msbuild.exe' 2>/dev/null | head -n 1 | tr -d '\r')"
    command -v cygpath >/dev/null 2>&1 && msbuild="$(cygpath -u "$msbuild")"
  fi
  [[ -n "$msbuild" && -x "$msbuild" ]] || { echo "error: MSBuild not found via vswhere" >&2; exit 1; }

  nuget_cmd=""
  for c in nuget nuget.exe; do
    command -v "$c" >/dev/null 2>&1 && { nuget_cmd="$c"; break; }
  done
  [[ -n "$nuget_cmd" ]] || { echo "error: nuget not found in PATH" >&2; exit 1; }

  "$nuget_cmd" restore msi.sln
  # MSYS2_ARG_CONV_EXCL keeps /p: flags from being mangled into paths.
  MSYS2_ARG_CONV_EXCL='*' "$msbuild" msi.sln \
    -p:Configuration=Release -p:Platform="$msi_platform" -p:TargetVersion=Windows10
)

BUILT_MSI="$(find "${WORK_DIR}/res/msi/Package/bin" -type f -name 'Package.msi' 2>/dev/null | head -n 1 || true)"
if [[ -z "${BUILT_MSI}" ]]; then
  BUILT_MSI="$(find "${WORK_DIR}" -maxdepth 6 -type f -iname '*.msi' 2>/dev/null | head -n 1 || true)"
fi
if [[ -z "${BUILT_MSI}" || ! -s "${BUILT_MSI}" ]]; then
  echo "error: no .msi artifact produced under ${WORK_DIR}; verify WiX packaging" >&2
  exit 1
fi

echo "[5/5] Staging isolated sidecar MSI -> ${OUT_MSI}"
mkdir -p "$(dirname "${OUT_MSI}")"
cp -f "${BUILT_MSI}" "${OUT_MSI}"
sha256sum "${OUT_MSI}"
echo "Done. Now run ./scripts/build-server.sh to embed the isolated sidecar MSI into bin/rmm-server."
