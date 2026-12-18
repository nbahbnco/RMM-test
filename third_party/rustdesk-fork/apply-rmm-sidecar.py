#!/usr/bin/env python3
"""
Idempotent sidecar patcher for upstream rustdesk/rustdesk (AGPL-3.0).

Isolates the compiled Windows client so it can coexist alongside a vanilla
RustDesk installation without colliding on:
  - Windows Service name (RustDesk -> RMMRustDesk)
  - Config directory (%AppData%\\RMMRustDesk\\config)
  - Named IPC pipes (\\\\.\\pipe\\RMMRustDesk\\...)
  - Install directory (C:\\Program Files\\RMMRustDesk)
  - Executable name (rmm-rustdesk.exe)
  - MSI UpgradeCode GUID (distinct UUID so Windows Installer won't overwrite vanilla RustDesk)
"""

from __future__ import annotations

import argparse
import pathlib
import re
import sys

SIDECAR_UPGRADE_CODE = "9A6F3B12-7E4C-4B61-A53E-84D1F0C92E77"


def patch_file(path: pathlib.Path, transform, dry_run: bool) -> bool:
    if not path.exists():
        return False
    original = path.read_text(encoding="utf-8")
    updated = transform(original)
    if updated == original:
        return False
    if not dry_run:
        path.write_text(updated, encoding="utf-8")
    return True


def patch_app_name(src: pathlib.Path, app_name: str, dry_run: bool) -> list[str]:
    changed: list[str] = []
    config_rs = src / "libs" / "hbb_common" / "src" / "config.rs"
    if not config_rs.exists():
        raise FileNotFoundError(f"Expected upstream file not found: {config_rs}")

    def _replace_app_name(text: str) -> str:
        # Upstream defines: pub static ref APP_NAME: RwLock<String> = RwLock::new("RustDesk".to_owned());
        # or: pub const APP_NAME: &str = "RustDesk";
        out = re.sub(
            r'(APP_NAME[^=\n]*=\s*(?:RwLock::new\()?")RustDesk(")',
            rf'\g<1>{app_name}\g<2>',
            text,
        )
        return out

    if patch_file(config_rs, _replace_app_name, dry_run):
        changed.append(str(config_rs.relative_to(src)))
    return changed


def patch_wix_msi(src: pathlib.Path, app_name: str, exe_stem: str, dry_run: bool) -> list[str]:
    changed: list[str] = []
    msi_dir = src / "res" / "msi"
    if not msi_dir.exists():
        return changed

    for wxs in sorted(msi_dir.rglob("*.wxs")):
        def _transform_wxs(text: str) -> str:
            out = text
            # Isolate UpgradeCode so MSI never upgrades/removes vanilla RustDesk
            out = re.sub(
                r'UpgradeCode="[0-9A-Fa-f-]{36}"',
                f'UpgradeCode="{SIDECAR_UPGRADE_CODE}"',
                out,
            )
            # Isolate Product Name, ProgramFiles folder, and Windows Service name
            out = out.replace('Name="RustDesk"', f'Name="{app_name}"')
            out = out.replace("Name='RustDesk'", f"Name='{app_name}'")
            out = re.sub(r'(?<![A-Za-z0-9_-])rustdesk\.exe', f"{exe_stem}.exe", out)
            out = re.sub(r'(?<![A-Za-z0-9_-])RustDesk Service', f"{app_name} Service", out)
            return out

        if patch_file(wxs, _transform_wxs, dry_run):
            changed.append(str(wxs.relative_to(src)))
    return changed


def patch_cargo_bin(src: pathlib.Path, exe_stem: str, dry_run: bool) -> list[str]:
    changed: list[str] = []
    cargo_toml = src / "Cargo.toml"
    if not cargo_toml.exists():
        return changed

    def _transform_cargo(text: str) -> str:
        # Rename default binary output in [[bin]] block if present; otherwise keep package name intact
        return re.sub(
            r'(\[\[bin\]\][\s\S]{0,200}?name\s*=\s*")rustdesk(")',
            rf'\g<1>{exe_stem}\g<2>',
            text,
            count=1,
        )

    if patch_file(cargo_toml, _transform_cargo, dry_run):
        changed.append("Cargo.toml")
    return changed


def main() -> int:
    ap = argparse.ArgumentParser(description="Patch upstream rustdesk checkout into isolated RMMRustDesk sidecar")
    ap.add_argument("--src", required=True, type=pathlib.Path, help="Path to cloned rustdesk/rustdesk repository")
    ap.add_argument("--app-name", default="RMMRustDesk", help="Isolated app/service/config name (default: RMMRustDesk)")
    ap.add_argument("--exe-name", default="rmm-rustdesk", help="Isolated executable stem without .exe (default: rmm-rustdesk)")
    ap.add_argument("--dry-run", action="store_true", help="Report files that would be modified without writing")
    args = ap.parse_args()

    src = args.src.resolve()
    if not src.is_dir():
        print(f"error: source directory does not exist: {src}", file=sys.stderr)
        return 1

    changed: list[str] = []
    changed += patch_app_name(src, args.app_name, args.dry_run)
    changed += patch_cargo_bin(src, args.exe_name, args.dry_run)
    changed += patch_wix_msi(src, args.app_name, args.exe_name, args.dry_run)

    mode = "DRY-RUN" if args.dry_run else "APPLIED"
    print(f"[{mode}] RMM sidecar patch (APP_NAME={args.app_name}, EXE={args.exe_name}.exe, UpgradeCode={SIDECAR_UPGRADE_CODE})")
    if not changed:
        print("  No changes required (already patched or upstream layout changed).")
    else:
        for rel in changed:
            print(f"  patched: {rel}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
