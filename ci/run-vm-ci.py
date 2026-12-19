#!/usr/bin/env python3
"""Local-only CI/CD orchestrator around the qemu:///session ephemeral Windows VM lab.

Runs exclusively on the local KVM host using:
  - Isolated Docker Compose project `rmmci` (ci/docker-compose.ci.yml)
  - Ephemeral host `bin/rmm-server` (admin :38090, mTLS :38443)
  - `.agents/skills/vm-env-control/vmexec` over QEMU Guest Agent (no SSH required)
  - `ci/remote/agent-smoke.ps1` + `ci/smoke_api.py` (with app deployments + RustDesk JIT)

Examples:
  python3 ci/run-vm-ci.py --tier fast
  python3 ci/run-vm-ci.py --tier full --reuse-running
  python3 ci/run-vm-ci.py --vms "Windows 10 x64,Windows 11 x64" --apps 7zip,notepadplusplus,rustdesk
"""
from __future__ import annotations

import argparse
import base64
import contextlib
import fcntl
import http.server
import json
import os
import secrets
import signal
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from datetime import UTC, datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
VMEXEC = ROOT / ".agents/skills/vm-env-control/vmexec"
COMPOSE_FILE = ROOT / "ci/docker-compose.ci.yml"
COMPOSE_PROJECT = "rmmci"
LIBVIRT_URI = "qemu:///session"
LOCK_FILE = "/tmp/rmm-vm-ci.lock"

CI_PG_DSN = "postgres://rmm:rmm_ci_password@127.0.0.1:35432/rmmci?sslmode=disable"
CI_VALKEY_ADDR = "127.0.0.1:36379"
CI_ADMIN_PORT = 38090
CI_AGENT_PORT = 38443
CI_S3_PORT = 38333
CI_BOOTSTRAP_HTTP_PORT = 38099
CI_S3_ACCESS_KEY = "rmm-ci-access-key"
CI_S3_SECRET_KEY = "rmm-ci-secret-key"
CI_S3_BUCKET = "rmm-ci-artifacts"
SLIRP_HOST_IP = "10.0.2.2"

TIERS: dict[str, list[str]] = {
    "fast": [
        "Windows 11 x64",
        "Windows Server 2022 core",
    ],
    "full": [
        "Windows 10 x64",
        "Windows 11 x64",
        "Windows Server 2019",
        "Windows Server 2022",
        "Windows Server 2022 core",
        "Windows Server 2025",
    ],
}

DEFAULT_APPS = "7zip,notepadplusplus"


def log(msg: str) -> None:
    ts = datetime.now().strftime("%H:%M:%S")
    print(f"[rmm-ci {ts}] {msg}", flush=True)


def run_cmd(cmd: list[str], *, check: bool = True, capture: bool = False, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        cmd,
        cwd=str(ROOT),
        check=check,
        capture_output=capture,
        text=True,
        env=env,
    )


def http_json(base: str, method: str, path: str, body: dict | None = None, token: str = "", timeout: int = 30):
    data = None if body is None else json.dumps(body).encode("utf-8")
    req = urllib.request.Request(base.rstrip("/") + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", f"Bearer {token}")
        req.add_header("Cookie", f"rmm_session={token}")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read()
            return resp.status, (json.loads(raw) if raw else {}), resp.headers
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw), e.headers
        except ValueError:
            return e.code, {"error": raw.decode("utf-8", "replace")}, e.headers


def list_running_vms() -> set[str]:
    res = run_cmd([str(VMEXEC), "--list"], capture=True)
    return {line.strip() for line in res.stdout.splitlines() if line.strip()}


def assert_transient_disk(vm: str) -> None:
    res = run_cmd(["virsh", "-c", LIBVIRT_URI, "dumpxml", vm], capture=True)
    if "<transient" not in res.stdout:
        raise RuntimeError(
            f"Refusing to run CI on '{vm}': <transient/> is missing from domain XML. "
            "Enable ephemeral disk before running local CI."
        )


def wait_vm_qga(vm: str, timeout_s: int = 120) -> bool:
    deadline = time.time() + timeout_s
    while time.time() < deadline:
        r = run_cmd([str(VMEXEC), "--ping", vm], check=False, capture=True)
        if r.returncode == 0:
            return True
        time.sleep(2)
    return False


def vmexec_ps(vm: str, script: str, timeout_s: int = 180) -> tuple[int, str]:
    wrapped = "[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); " + script
    r = run_cmd(
        [str(VMEXEC), vm, "-p", "--timeout", str(timeout_s), wrapped],
        check=False,
        capture=True,
    )
    return r.returncode, (r.stdout or "") + (r.stderr or "")


def qga_write_file(vm: str, guest_path: str, content: bytes) -> None:
    def qga(payload: dict):
        res = run_cmd(
            ["virsh", "-c", LIBVIRT_URI, "qemu-agent-command", vm, json.dumps(payload)],
            capture=True,
        )
        return json.loads(res.stdout)["return"]

    fh = qga({"execute": "guest-file-open", "arguments": {"path": guest_path, "mode": "wb"}})
    try:
        chunk_sz = 48 * 1024
        for off in range(0, len(content), chunk_sz):
            qga({
                "execute": "guest-file-write",
                "arguments": {
                    "handle": fh,
                    "buf-b64": base64.b64encode(content[off : off + chunk_sz]).decode("ascii"),
                },
            })
    finally:
        qga({"execute": "guest-file-close", "arguments": {"handle": fh}})


def shutdown_vm(vm: str, wait_s: int = 45) -> None:
    log(f"Shutting down ephemeral VM '{vm}'...")
    run_cmd(["virsh", "-c", LIBVIRT_URI, "shutdown", vm], check=False, capture=True)
    deadline = time.time() + wait_s
    while time.time() < deadline:
        if vm not in list_running_vms():
            log(f"VM '{vm}' shut down cleanly (transient overlay discarded).")
            return
        time.sleep(2)
    log(f"VM '{vm}' did not stop within {wait_s}s; forcing destroy...")
    run_cmd(["virsh", "-c", LIBVIRT_URI, "destroy", vm], check=False, capture=True)


def run_stage0(skip_build: bool, skip_security: bool, run_unit_tests: bool) -> None:
    log("=== Stage 0: Local Static, Build & Security Gate ===")
    if not skip_security:
        run_cmd(["bash", "ci/security-scan.sh", "--fast"])
    if not skip_build:
        run_cmd(["bash", "scripts/build-server.sh"])
        # Mirror embedded Windows agent to bin/rmm-agent.exe too
        run_cmd(["make", "build-agent-windows"])
    if run_unit_tests:
        run_cmd(["go", "test", "./internal/server/api/...", "./internal/server/rustdesk/...", "./internal/agent/rustdesk/...", "./pkg/...", "./internal/server/auth/...", "./internal/server/admx/...", "./internal/server/ad/...", "./internal/server/bitlocker/...", "./internal/server/localusers/...", "./internal/server/agentbin/..."])


def run_go_tests_against_ci(run_dir: Path) -> dict:
    """Run full `go test -race -p 1 ./...` against a disposable `rmmci_unit` DB and CI Valkey."""
    log("=== Stage 1A: Full Go Unit & Integration Tests (-race -p 1 ./...) ===")
    report_path = run_dir / "go-tests" / "report-go-tests.json"
    report_path.parent.mkdir(parents=True, exist_ok=True)
    log_path = report_path.parent / "go-test.log"
    result: dict = {"vm": "Go Tests (-race -p 1)", "status": "fail", "report": str(report_path)}

    unit_db = "rmmci_unit"
    run_cmd(["docker", "exec", "rmmci-pg", "psql", "-U", "rmm", "-d", "rmmci", "-c", f"DROP DATABASE IF EXISTS {unit_db};"], check=False, capture=True)
    run_cmd(["docker", "exec", "rmmci-pg", "psql", "-U", "rmm", "-d", "rmmci", "-c", f"CREATE DATABASE {unit_db};"])
    try:
        env = os.environ.copy()
        env["RMM_TEST_PG_DSN"] = f"postgres://rmm:rmm_ci_password@127.0.0.1:35432/{unit_db}?sslmode=disable"
        env["RMM_TEST_VALKEY_ADDR"] = CI_VALKEY_ADDR
        proc = subprocess.run(
            ["go", "test", "-race", "-p", "1", "-json", "./..."],
            cwd=str(ROOT),
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
        raw_out = (proc.stdout or "") + (proc.stderr or "")
        log_path.write_text(raw_out, encoding="utf-8")

        pkg_pass = pkg_fail = pkg_skip = 0
        test_pass = test_fail = test_skip = 0
        failed_items: list[str] = []
        for line in (proc.stdout or "").splitlines():
            line = line.strip()
            if not line.startswith("{"):
                continue
            try:
                ev = json.loads(line)
            except json.JSONDecodeError:
                continue
            act = ev.get("Action")
            pkg = ev.get("Package", "")
            test = ev.get("Test", "")
            if not test:
                if act == "pass":
                    pkg_pass += 1
                elif act == "fail":
                    pkg_fail += 1
                    failed_items.append(pkg)
                elif act == "skip":
                    pkg_skip += 1
            else:
                if act == "pass":
                    test_pass += 1
                elif act == "fail":
                    test_fail += 1
                    failed_items.append(f"{pkg}:{test}")
                elif act == "skip":
                    test_skip += 1

        report = {
            "target": "Go Tests (-race -p 1)",
            "passed": test_pass,
            "failed": test_fail if test_fail else (pkg_fail if proc.returncode != 0 else 0),
            "skipped": test_skip,
            "packages_passed": pkg_pass,
            "packages_failed": pkg_fail,
            "packages_skipped": pkg_skip,
            "failed_items": failed_items[:30],
        }
        report_path.write_text(json.dumps(report, indent=2), encoding="utf-8")
        result["smoke_exit"] = proc.returncode
        result["summary"] = {
            "passed": report["passed"],
            "failed": report["failed"],
            "skipped": report["skipped"],
        }
        if proc.returncode == 0:
            result["status"] = "pass"
            log(f"[go-test] PASS  {test_pass} tests passed, {test_skip} skipped across {pkg_pass} packages")
        else:
            result["error"] = f"failed: {', '.join(failed_items[:6]) or f'exit {proc.returncode}'}"
            log(f"[go-test] FAIL  {result['error']} (see {log_path})")
        return result
    finally:
        run_cmd(["docker", "exec", "rmmci-pg", "psql", "-U", "rmm", "-d", "rmmci", "-c", f"DROP DATABASE IF EXISTS {unit_db};"], check=False, capture=True)
        run_cmd(["docker", "exec", "rmmci-vk", "valkey-cli", "FLUSHALL"], check=False, capture=True)


def run_module_smoke_tests(*, api_base: str, session_tok: str, run_dir: Path) -> dict:
    log("=== Stage 2A: Control-Plane Module Smoke Suite ===")
    mod_dir = run_dir / "modules"
    mod_dir.mkdir(parents=True, exist_ok=True)
    report_path = mod_dir / "report-modules.json"
    result: dict = {"vm": "Control Plane Modules", "status": "fail", "report": str(report_path)}

    cmd = [
        sys.executable,
        str(ROOT / "ci/smoke_modules.py"),
        "--api", api_base,
        "--report", str(report_path),
    ]
    if session_tok:
        cmd += ["--token", session_tok]
    proc = run_cmd(cmd, check=False)
    result["smoke_exit"] = proc.returncode
    if report_path.exists():
        rep = json.loads(report_path.read_text(encoding="utf-8"))
        result["summary"] = {
            "passed": rep.get("passed", 0),
            "failed": rep.get("failed", 0),
            "skipped": rep.get("skipped", 0),
        }
        result["checks"] = rep.get("checks", [])
    result["status"] = "pass" if proc.returncode == 0 else "fail"
    return result


def start_ci_stack(run_dir: Path, admin_pass: str, *, skip_relay: bool = False, run_go_tests: bool = False) -> tuple[subprocess.Popen[str], str, str, str, dict | None]:
    log("=== Stage 1: Starting Isolated Local CI Stack (project: rmmci) ===")
    host_lan_ip = detect_host_lan_ip()
    rd_dir = (run_dir / "rustdesk-server").resolve()
    rd_dir.mkdir(parents=True, exist_ok=True)
    compose_env = os.environ.copy()
    compose_env["RMM_CI_PUBLIC_HOST"] = host_lan_ip
    compose_env["RMM_CI_RUSTDESK_DIR"] = str(rd_dir)

    run_cmd(["docker", "compose", "-p", COMPOSE_PROJECT, "-f", str(COMPOSE_FILE), "down", "-v"], check=False, capture=True, env=compose_env)
    up_cmd = ["docker", "compose", "-p", COMPOSE_PROJECT, "-f", str(COMPOSE_FILE), "up", "-d", "--wait"]
    if skip_relay:
        # UI-only runs don't need live hbbs/hbbr containers; skipping them avoids
        # colliding with deploy/docker-compose.yml on host ports 21115-21119.
        up_cmd += ["pg", "vk", "swfs"]
    run_cmd(up_cmd, env=compose_env)

    go_test_res: dict | None = None
    if run_go_tests:
        go_test_res = run_go_tests_against_ci(run_dir)

    rd_pub_file = rd_dir / "id_ed25519.pub"
    if skip_relay:
        dummy_pub = base64.b64encode(secrets.token_bytes(32)).decode("ascii")
        rd_pub_file.write_text(dummy_pub + "\n", encoding="utf-8")
        log(f"Skipping CI hbbs/hbbr containers (using synthetic 44-char key for UI-only run): {dummy_pub[:18]}...")
    else:
        rd_deadline = time.time() + 20
        while time.time() < rd_deadline:
            if rd_pub_file.exists() and rd_pub_file.read_text(encoding="utf-8").strip():
                break
            time.sleep(0.5)
        if rd_pub_file.exists():
            log(f"Self-hosted RustDesk hbbs keypair ready: {rd_pub_file.read_text(encoding='utf-8').strip()[:18]}...")
        else:
            log("WARNING: RustDesk hbbs id_ed25519.pub not yet visible; rmm-server will reload dynamically once created.")

    srv_log_path = run_dir / "rmm-server.log"
    # Handle intentionally outlives this function: it is the server's stdout for the whole CI run.
    srv_log = open(srv_log_path, "w", encoding="utf-8")  # noqa: SIM115
    env = os.environ.copy()
    env.update({
        "RMM_PG_DSN": CI_PG_DSN,
        "RMM_VALKEY_ADDR": CI_VALKEY_ADDR,
        "RMM_PUBLIC_HOST": host_lan_ip,
        "RMM_EXTRA_SANS": f"{host_lan_ip},192.168.122.1,10.0.2.2,127.0.0.1,localhost",
        "RMM_S3_ENDPOINT": f"http://{host_lan_ip}:{CI_S3_PORT}",
        "RMM_S3_ACCESS_KEY": CI_S3_ACCESS_KEY,
        "RMM_S3_SECRET_KEY": CI_S3_SECRET_KEY,
        "RMM_S3_BUCKET": CI_S3_BUCKET,
        "RMM_AGENT_LISTEN": f"0.0.0.0:{CI_AGENT_PORT}",
        "RMM_ADMIN_LISTEN": f"127.0.0.1:{CI_ADMIN_PORT}",
        "RMM_ADMIN_EMAIL": "ci-admin@rmm.local",
        "RMM_ADMIN_PASSWORD": admin_pass,
        "RMM_RUSTDESK_HOST": host_lan_ip,
        "RMM_RUSTDESK_API_URL": f"http://127.0.0.1:{CI_ADMIN_PORT}",
        "RMM_RUSTDESK_KEY_FILE": str(rd_pub_file),
    })
    log(f"Using shared host/guest endpoint IP: {host_lan_ip} (agent :{CI_AGENT_PORT}, S3 :{CI_S3_PORT}, RustDesk hbbs :21116)")

    proc = subprocess.Popen(
        [str(ROOT / "bin/rmm-server")],
        cwd=str(ROOT),
        env=env,
        stdout=srv_log,
        stderr=subprocess.STDOUT,
        text=True,
    )

    api_base = f"http://127.0.0.1:{CI_ADMIN_PORT}"
    deadline = time.time() + 45
    healthy = False
    while time.time() < deadline:
        if proc.poll() is not None:
            srv_log.flush()
            raise RuntimeError(f"rmm-server exited early ({proc.returncode}); see {srv_log_path}")
        with contextlib.suppress(OSError):
            code, _, _ = http_json(api_base, "GET", "/api/v1/health", timeout=3)
            if code == 200:
                healthy = True
                break
        time.sleep(1)

    if not healthy:
        raise RuntimeError(f"rmm-server failed health check within 45s; see {srv_log_path}")

    # Login as CI admin to get session cookie/token
    code, _, hdrs = http_json(api_base, "POST", "/api/v1/auth/login", {
        "email": "ci-admin@rmm.local",
        "password": admin_pass,
    })
    session_tok = ""
    if code == 200:
        for sc in hdrs.get_all("Set-Cookie") or []:
            if sc.startswith("rmm_session="):
                session_tok = sc.split("rmm_session=", 1)[1].split(";", 1)[0]
                break

    # Mint single-run enrollment token
    code, tok_res, _ = http_json(api_base, "POST", "/api/v1/tokens", {
        "label": f"local-ci-{run_dir.name}",
        "max_uses": 20,
    }, token=session_tok)
    if code not in (200, 201) or not tok_res.get("token"):
        raise RuntimeError(f"Failed to create CI enrollment token: HTTP {code} {tok_res}")

    enroll_token = tok_res["token"]
    log(f"CI rmm-server ready at {api_base} (agent mTLS https://{host_lan_ip}:{CI_AGENT_PORT})")
    return proc, host_lan_ip, session_tok, enroll_token, go_test_res


def detect_host_lan_ip() -> str:
    """Return host LAN IPv4 reachable by both the Linux host and QEMU SLIRP guests.
    Explicitly avoids VPN tunnels (proton0/wg/tun/tailscale) and Docker bridges.
    """
    skip_prefixes = ("lo", "proton", "tun", "tap", "wg", "tailscale", "docker", "br-", "veth", "virbr")
    try:
        out = subprocess.check_output(["ip", "-4", "-o", "addr", "show", "scope", "global"], text=True)
        candidates: list[tuple[int, str]] = []
        for line in out.splitlines():
            parts = line.split()
            if len(parts) < 4:
                continue
            iface = parts[1]
            ip = parts[3].split("/")[0]
            if any(iface.startswith(p) for p in skip_prefixes):
                continue
            prio = 0 if (iface == "br0" or iface.startswith(("en", "eth", "wl"))) else 1
            candidates.append((prio, ip))
        if candidates:
            candidates.sort()
            return candidates[0][1]
    except (OSError, subprocess.SubprocessError) as exc:
        log(f"detect_host_lan_ip: 'ip addr' probe failed ({exc}); trying socket fallback")
    import socket
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        s.connect(("192.168.100.1", 80))
        ip = s.getsockname()[0]
        if ip and not ip.startswith("127."):
            return ip
    except OSError as exc:
        log(f"detect_host_lan_ip: socket probe failed ({exc}); using 127.0.0.1")
    finally:
        s.close()
    return "127.0.0.1"


def start_bootstrap_http_server(agent_exe: Path, agent_msi: Path | None = None) -> http.server.ThreadingHTTPServer:
    """Serve freshly compiled rmm-agent.exe (and optional WiX MSI) over plain HTTP for PowerShell 5.1 bootstrap."""
    exe_data = agent_exe.read_bytes()
    msi_data = agent_msi.read_bytes() if (agent_msi and agent_msi.exists()) else None

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path == "/rmm-agent.exe":
                self.send_response(200)
                self.send_header("Content-Type", "application/octet-stream")
                self.send_header("Content-Length", str(len(exe_data)))
                self.end_headers()
                self.wfile.write(exe_data)
            elif self.path == "/rmm-agent-windows-amd64.msi" and msi_data is not None:
                self.send_response(200)
                self.send_header("Content-Type", "application/octet-stream")
                self.send_header("Content-Length", str(len(msi_data)))
                self.end_headers()
                self.wfile.write(msi_data)
            else:
                self.send_error(404)

        def log_message(self, format, *args):
            return

    srv = http.server.ThreadingHTTPServer(("0.0.0.0", CI_BOOTSTRAP_HTTP_PORT), Handler)
    t = threading.Thread(target=srv.serve_forever, daemon=True)
    t.start()
    return srv


def prewarm_apps(api_base: str, session_tok: str, app_slugs: list[str]) -> None:
    if not app_slugs:
        return
    log(f"Pre-instantiating test app packages into CI SeaweedFS: {', '.join(app_slugs)}")
    for slug in app_slugs:
        t0 = time.time()
        code, res, _ = http_json(
            api_base,
            "POST",
            f"/api/v1/templates/{slug}/instantiate",
            {"version_mode": "latest"},
            token=session_tok,
            timeout=240,
        )
        if code in (200, 201) and isinstance(res, dict) and res.get("id"):
            log(f"  + {slug} ready in SeaweedFS: v{res.get('version')} ({time.time() - t0:.1f}s)")
        else:
            log(f"  ! {slug} pre-instantiate returned HTTP {code}: {res}")


def test_single_vm(
    vm: str,
    *,
    api_base: str,
    host_ip: str,
    session_tok: str,
    enroll_token: str,
    app_slugs: list[str],
    verify_rustdesk: bool,
    reuse_running: bool,
    use_msi: bool,
    run_dir: Path,
) -> dict:
    slug = vm.lower().replace(" ", "-")
    vm_dir = run_dir / slug
    vm_dir.mkdir(parents=True, exist_ok=True)
    report_path = vm_dir / f"report-{slug}.json"
    result: dict = {"vm": vm, "status": "fail", "report": str(report_path)}

    assert_transient_disk(vm)
    was_running = vm in list_running_vms()
    started_by_ci = False

    try:
        if was_running and not reuse_running:
            log(f"VM '{vm}' is already running; cycling for a clean ephemeral boot...")
            shutdown_vm(vm)
            was_running = False

        if not was_running:
            log(f"Starting ephemeral VM '{vm}'...")
            run_cmd(["virsh", "-c", LIBVIRT_URI, "start", vm])
            started_by_ci = True
        else:
            log(f"Reusing already-running ephemeral VM '{vm}' (--reuse-running)...")

        if not wait_vm_qga(vm, timeout_s=120):
            result["error"] = "qemu-guest-agent did not respond within 120s"
            log(f"[{vm}] FAIL: {result['error']}")
            return result

        # Sync guest clock to exact host UTC nanoseconds via QGA so freshly minted mTLS certs are valid
        set_time_payload = json.dumps({"execute": "guest-set-time", "arguments": {"time": time.time_ns()}})
        run_cmd(["virsh", "-c", LIBVIRT_URI, "qemu-agent-command", vm, set_time_payload], check=False, capture=True)

        # Push agent-smoke.ps1 and enrollment token (via temp file, never argv/env)
        smoke_ps = (ROOT / "ci/remote/agent-smoke.ps1").read_bytes()
        qga_write_file(vm, r"C:\Windows\Temp\agent-smoke.ps1", smoke_ps)
        qga_write_file(vm, r"C:\Windows\Temp\rmm-ci-token.txt", enroll_token.encode("utf-8"))

        server_url = f"https://{host_ip}:{CI_AGENT_PORT}"
        if use_msi:
            msi_dl = f"http://{host_ip}:{CI_BOOTSTRAP_HTTP_PORT}/rmm-agent-windows-amd64.msi"
            bootstrap_ps = (
                "$ErrorActionPreference = 'Stop'\n"
                "$ProgressPreference = 'SilentlyContinue'\n"
                f"$dl = '{msi_dl}'\n"
                "$msi = 'C:\\Windows\\Temp\\rmm-agent-windows-amd64.msi'\n"
                "$msiLog = 'C:\\Windows\\Temp\\rmm-agent-msi.log'\n"
                "Invoke-WebRequest -Uri $dl -OutFile $msi -UseBasicParsing\n"
                "$tokFile = 'C:\\Windows\\Temp\\rmm-ci-token.txt'\n"
                "$tok = (Get-Content -Path $tokFile -Raw).Trim()\n"
                "Remove-Item -Path $tokFile -Force -ErrorAction SilentlyContinue\n"
                f"$args = @('/i', $msi, '/qn', '/norestart', '/l*v', $msiLog, \"SERVER={server_url}\", \"TOKEN=$tok\", 'STATE_DIR=C:\\RMMAgentCI', 'WITH_RUSTDESK=1')\n"
                "$p = Start-Process -FilePath 'msiexec.exe' -ArgumentList $args -Wait -PassThru\n"
                "Write-Output ('MSI_INSTALL_EXIT=' + $p.ExitCode)\n"
                "if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) {\n"
                "  if (Test-Path $msiLog) { Get-Content $msiLog -Tail 80 }\n"
                "  exit $p.ExitCode\n"
                "}\n"
                "$svc = Get-Service RMMAgent -ErrorAction SilentlyContinue\n"
                "$st = Get-Content 'C:\\RMMAgentCI\\state.json' -Raw | ConvertFrom-Json\n"
                "$tpm = $false; try { $tpm = [bool](Get-Tpm).TpmPresent } catch {}\n"
                "$res = [ordered]@{ host=$env:COMPUTERNAME; installer='wix-msi'; service=$(if($svc){[string]$svc.Status}else{'missing'}); agent_id=$st.agent_id; org_id=$st.org_id; tpm_present=$tpm; exe_installed=(Test-Path 'C:\\Program Files\\RMMAgent\\rmm-agent.exe'); rd_msi_staged=(Test-Path 'C:\\Program Files\\RMMAgent\\rustdesk-bundle.msi') }\n"
                "Write-Output ('RMM_CI_RESULT=' + ($res | ConvertTo-Json -Compress))\n"
                "if (-not $svc -or $svc.Status -ne 'Running') { exit 2 }\n"
            )
            log(f"[{vm}] Downloading WiX MSI and running silent msiexec /i against {server_url}...")
        else:
            bootstrap_dl = f"http://{host_ip}:{CI_BOOTSTRAP_HTTP_PORT}/rmm-agent.exe"
            bootstrap_ps = (
                "$ErrorActionPreference = 'Stop'\n"
                "$ProgressPreference = 'SilentlyContinue'\n"
                "Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass -Force\n"
                f"$dl = '{bootstrap_dl}'\n"
                "$exe = 'C:\\Windows\\Temp\\rmm-agent.exe'\n"
                "Invoke-WebRequest -Uri $dl -OutFile $exe -UseBasicParsing\n"
                "$tokFile = 'C:\\Windows\\Temp\\rmm-ci-token.txt'\n"
                "$env:RMM_CI_ENROLL_TOKEN = (Get-Content -Path $tokFile -Raw).Trim()\n"
                "Remove-Item -Path $tokFile -Force -ErrorAction SilentlyContinue\n"
                f"& 'C:\\Windows\\Temp\\agent-smoke.ps1' -ServerUrl '{server_url}' -AgentExe $exe -StateDir 'C:\\RMMAgentCI' -KeepInstalled\n"
            )
            log(f"[{vm}] Downloading agent binary, enrolling, and installing service + bundled RustDesk against {server_url}...")
        rc, out = vmexec_ps(vm, bootstrap_ps, timeout_s=240)
        (vm_dir / "bootstrap.log").write_text(out, encoding="utf-8")

        agent_id = ""
        tpm_present = False
        for line in out.splitlines():
            if "RMM_CI_RESULT=" in line:
                raw_json = line.split("RMM_CI_RESULT=", 1)[1].strip()
                parsed = json.loads(raw_json)
                agent_id = parsed.get("agent_id", "")
                tpm_present = bool(parsed.get("tpm_present", False))
                result["bootstrap"] = parsed
                break

        if rc != 0 or not agent_id:
            result["error"] = f"agent bootstrap failed (rc={rc}); see {vm_dir / 'bootstrap.log'}"
            log(f"[{vm}] FAIL: {result['error']}")
            return result

        log(f"[{vm}] Enrolled as agent_id={agent_id} (tpm_present={tpm_present}); running smoke_api.py...")
        cmd = [
            sys.executable,
            str(ROOT / "ci/smoke_api.py"),
            "--api", api_base,
            "--agent-id", agent_id,
            "--name", slug,
            "--report", str(report_path),
        ]
        if session_tok:
            cmd += ["--token", session_tok]
        if "windows 11" in vm.lower():
            cmd.append("--expect-tpm")
        if app_slugs:
            cmd += ["--deploy-apps", ",".join(app_slugs)]
        if verify_rustdesk:
            if "core" in vm.lower():
                log(f"[{vm}] Server Core target: RustDesk MSI deployment tested; GUI remote-desktop service check skipped.")
            else:
                cmd.append("--verify-rustdesk")

        smoke_proc = run_cmd(cmd, check=False)
        result["smoke_exit"] = smoke_proc.returncode
        if report_path.exists():
            rep = json.loads(report_path.read_text(encoding="utf-8"))
            result["summary"] = {
                "passed": rep.get("passed", 0),
                "failed": rep.get("failed", 0),
                "skipped": rep.get("skipped", 0),
            }
            result["checks"] = rep.get("checks", [])

        if smoke_proc.returncode == 0:
            if use_msi:
                log(f"[{vm}] Verifying clean WiX MSI uninstall (msiexec /x)...")
                uninst_ps = (
                    "$msi = 'C:\\Windows\\Temp\\rmm-agent-windows-amd64.msi'\n"
                    "$p = Start-Process -FilePath 'msiexec.exe' -ArgumentList @('/x', $msi, '/qn', '/norestart') -Wait -PassThru\n"
                    "$svc = Get-Service RMMAgent -ErrorAction SilentlyContinue\n"
                    "$exe = Test-Path 'C:\\Program Files\\RMMAgent\\rmm-agent.exe'\n"
                    "Write-Output ('MSI_UNINSTALL_EXIT=' + $p.ExitCode + ';SVC_GONE=' + (-not [bool]$svc) + ';EXE_GONE=' + (-not $exe))\n"
                    "if ($p.ExitCode -ne 0 -or $svc -or $exe) { exit 1 }\n"
                )
                urc, uout = vmexec_ps(vm, uninst_ps, timeout_s=90)
                (vm_dir / "msi-uninstall.log").write_text(uout, encoding="utf-8")
                if urc != 0:
                    result["status"] = "fail"
                    result["error"] = f"MSI uninstall check failed (rc={urc}): {uout.strip()}"
                else:
                    log(f"[{vm}] PASS  msi.uninstall - {uout.strip().splitlines()[-1]}")
                    result["status"] = "pass"
            else:
                result["status"] = "pass"
        else:
            # Collect agent log forensics before tearing down VM
            _, alog = vmexec_ps(
                vm,
                "if (Test-Path 'C:\\RMMAgentCI\\agent.log') { Get-Content 'C:\\RMMAgentCI\\agent.log' -Tail 200 }",
                timeout_s=30,
            )
            (vm_dir / "agent.log").write_text(alog, encoding="utf-8")
            result["status"] = "fail"

        return result
    except Exception as exc:  # noqa: BLE001 - top-level per-VM guard: record and continue the matrix
        result["error"] = str(exc)
        log(f"[{vm}] ERROR: {exc}")
        return result
    finally:
        # Clean up CI agent if reusing a running VM; otherwise shut down ephemeral VM to discard all writes.
        if started_by_ci or not reuse_running:
            if vm in list_running_vms():
                shutdown_vm(vm)
        else:
            log(f"[{vm}] Leaving already-running ephemeral VM up (--reuse-running); stopping CI RMMAgent service...")
            vmexec_ps(
                vm,
                "if (Test-Path 'C:\\Windows\\Temp\\rmm-agent.exe') { "
                "& 'C:\\Windows\\Temp\\rmm-agent.exe' stop 2>$null; "
                "& 'C:\\Windows\\Temp\\rmm-agent.exe' uninstall 2>$null } "
                "Remove-Item -Recurse -Force 'C:\\RMMAgentCI' -ErrorAction SilentlyContinue",
                timeout_s=45,
            )


def bootstrap_vm_agent(
    vm: str,
    *,
    host_ip: str,
    enroll_token: str,
    use_msi: bool,
    vm_dir: Path,
) -> tuple[int, dict, str]:
    set_time_payload = json.dumps({"execute": "guest-set-time", "arguments": {"time": time.time_ns()}})
    run_cmd(["virsh", "-c", LIBVIRT_URI, "qemu-agent-command", vm, set_time_payload], check=False, capture=True)

    smoke_ps = (ROOT / "ci/remote/agent-smoke.ps1").read_bytes()
    qga_write_file(vm, r"C:\Windows\Temp\agent-smoke.ps1", smoke_ps)
    qga_write_file(vm, r"C:\Windows\Temp\rmm-ci-token.txt", enroll_token.encode("utf-8"))

    server_url = f"https://{host_ip}:{CI_AGENT_PORT}"
    if use_msi:
        msi_dl = f"http://{host_ip}:{CI_BOOTSTRAP_HTTP_PORT}/rmm-agent-windows-amd64.msi"
        bootstrap_ps = (
            "$ErrorActionPreference = 'Stop'\n"
            "$ProgressPreference = 'SilentlyContinue'\n"
            f"$dl = '{msi_dl}'\n"
            "$msi = 'C:\\Windows\\Temp\\rmm-agent-windows-amd64.msi'\n"
            "$msiLog = 'C:\\Windows\\Temp\\rmm-agent-msi.log'\n"
            "Invoke-WebRequest -Uri $dl -OutFile $msi -UseBasicParsing\n"
            "$tokFile = 'C:\\Windows\\Temp\\rmm-ci-token.txt'\n"
            "$tok = (Get-Content -Path $tokFile -Raw).Trim()\n"
            "Remove-Item -Path $tokFile -Force -ErrorAction SilentlyContinue\n"
            f"$args = @('/i', $msi, '/qn', '/norestart', '/l*v', $msiLog, \"SERVER={server_url}\", \"TOKEN=$tok\", 'STATE_DIR=C:\\RMMAgentCI', 'WITH_RUSTDESK=0')\n"
            "$p = Start-Process -FilePath 'msiexec.exe' -ArgumentList $args -Wait -PassThru\n"
            "Write-Output ('MSI_INSTALL_EXIT=' + $p.ExitCode)\n"
            "if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) {\n"
            "  if (Test-Path $msiLog) { Get-Content $msiLog -Tail 80 }\n"
            "  exit $p.ExitCode\n"
            "}\n"
            "$svc = Get-Service RMMAgent -ErrorAction SilentlyContinue\n"
            "$st = Get-Content 'C:\\RMMAgentCI\\state.json' -Raw | ConvertFrom-Json\n"
            "$res = [ordered]@{ host=$env:COMPUTERNAME; installer='wix-msi'; service=$(if($svc){[string]$svc.Status}else{'missing'}); agent_id=$st.agent_id; org_id=$st.org_id }\n"
            "Write-Output ('RMM_CI_RESULT=' + ($res | ConvertTo-Json -Compress))\n"
            "if (-not $svc -or $svc.Status -ne 'Running') { exit 2 }\n"
        )
    else:
        bootstrap_dl = f"http://{host_ip}:{CI_BOOTSTRAP_HTTP_PORT}/rmm-agent.exe"
        bootstrap_ps = (
            "$ErrorActionPreference = 'Stop'\n"
            "$ProgressPreference = 'SilentlyContinue'\n"
            "Set-ExecutionPolicy -Scope Process -ExecutionPolicy Bypass -Force\n"
            f"$dl = '{bootstrap_dl}'\n"
            "$exe = 'C:\\Windows\\Temp\\rmm-agent.exe'\n"
            "Invoke-WebRequest -Uri $dl -OutFile $exe -UseBasicParsing\n"
            "$tokFile = 'C:\\Windows\\Temp\\rmm-ci-token.txt'\n"
            "$env:RMM_CI_ENROLL_TOKEN = (Get-Content -Path $tokFile -Raw).Trim()\n"
            "Remove-Item -Path $tokFile -Force -ErrorAction SilentlyContinue\n"
            f"& 'C:\\Windows\\Temp\\agent-smoke.ps1' -ServerUrl '{server_url}' -AgentExe $exe -StateDir 'C:\\RMMAgentCI' -KeepInstalled\n"
        )

    rc, out = vmexec_ps(vm, bootstrap_ps, timeout_s=240)
    (vm_dir / f"bootstrap-{vm.lower().replace(' ', '-')}.log").write_text(out, encoding="utf-8")
    parsed: dict = {}
    for line in out.splitlines():
        if "RMM_CI_RESULT=" in line:
            parsed = json.loads(line.split("RMM_CI_RESULT=", 1)[1].strip())
            break
    return rc, parsed, out


def test_ad_pair(
    *,
    dc_vm: str,
    member_vm: str,
    api_base: str,
    host_ip: str,
    session_tok: str,
    enroll_token: str,
    reuse_running: bool,
    use_msi: bool,
    run_dir: Path,
) -> dict:
    ad_dir = run_dir / "ad-lab"
    ad_dir.mkdir(parents=True, exist_ok=True)
    report_path = ad_dir / "report-ad-lab.json"
    result: dict = {"vm": f"AD Lab ({dc_vm} + {member_vm})", "status": "fail", "report": str(report_path)}

    assert_transient_disk(dc_vm)
    assert_transient_disk(member_vm)
    running = list_running_vms()
    started_dc = False
    started_mem = False

    try:
        if not reuse_running:
            for vm in (member_vm, dc_vm):
                if vm in running:
                    log(f"[ad-lab] Cycling '{vm}' for a clean ephemeral boot...")
                    shutdown_vm(vm)
            running = list_running_vms()

        if dc_vm not in running:
            log(f"[ad-lab] Starting DC '{dc_vm}' first...")
            run_cmd(["virsh", "-c", LIBVIRT_URI, "start", dc_vm])
            started_dc = True
            if not wait_vm_qga(dc_vm, timeout_s=150):
                result["error"] = f"QGA did not respond on DC '{dc_vm}'"
                return result
            time.sleep(10)
        if member_vm not in running:
            log(f"[ad-lab] Starting Domain Member '{member_vm}'...")
            run_cmd(["virsh", "-c", LIBVIRT_URI, "start", member_vm])
            started_mem = True
            if not wait_vm_qga(member_vm, timeout_s=150):
                result["error"] = f"QGA did not respond on Member '{member_vm}'"
                return result
        else:
            if not wait_vm_qga(dc_vm, timeout_s=60) or not wait_vm_qga(member_vm, timeout_s=60):
                result["error"] = "QGA not responding on AD pair"
                return result

        log(f"[ad-lab] Enrolling DC '{dc_vm}'...")
        rc1, p1, _ = bootstrap_vm_agent(dc_vm, host_ip=host_ip, enroll_token=enroll_token, use_msi=use_msi, vm_dir=ad_dir)
        dc_aid = p1.get("agent_id", "")
        org_id = p1.get("org_id", "")
        if rc1 != 0 or not dc_aid or not org_id:
            result["error"] = f"DC bootstrap failed (rc={rc1})"
            return result

        log(f"[ad-lab] Enrolling Member '{member_vm}'...")
        rc2, p2, _ = bootstrap_vm_agent(member_vm, host_ip=host_ip, enroll_token=enroll_token, use_msi=use_msi, vm_dir=ad_dir)
        mem_aid = p2.get("agent_id", "")
        if rc2 != 0 or not mem_aid:
            result["error"] = f"Member bootstrap failed (rc={rc2})"
            return result

        log(f"[ad-lab] Enrolled DC={dc_aid} Member={mem_aid} org={org_id}; running ci/smoke_ad.py...")
        cmd = [
            sys.executable,
            str(ROOT / "ci/smoke_ad.py"),
            "--api", api_base,
            "--org-id", org_id,
            "--dc-agent-id", dc_aid,
            "--member-agent-id", mem_aid,
            "--report", str(report_path),
        ]
        if session_tok:
            cmd += ["--token", session_tok]
        proc = run_cmd(cmd, check=False)
        result["smoke_exit"] = proc.returncode
        if report_path.exists():
            rep = json.loads(report_path.read_text(encoding="utf-8"))
            result["summary"] = {
                "passed": rep.get("passed", 0),
                "failed": rep.get("failed", 0),
                "skipped": rep.get("skipped", 0),
            }
            result["checks"] = rep.get("checks", [])
        result["status"] = "pass" if proc.returncode == 0 else "fail"
        return result
    except Exception as exc:  # noqa: BLE001 - top-level per-VM guard: record and continue the matrix
        result["error"] = str(exc)
        log(f"[ad-lab] ERROR: {exc}")
        return result
    finally:
        if started_mem or started_dc or not reuse_running:
            for vm in (member_vm, dc_vm):
                if vm in list_running_vms():
                    shutdown_vm(vm)
        else:
            for vm in (member_vm, dc_vm):
                log(f"[ad-lab] Cleaning CI agent on '{vm}' (--reuse-running)...")
                vmexec_ps(
                    vm,
                    "if (Test-Path 'C:\\Windows\\Temp\\rmm-agent-windows-amd64.msi') { Start-Process msiexec.exe -ArgumentList @('/x','C:\\Windows\\Temp\\rmm-agent-windows-amd64.msi','/qn','/norestart') -Wait } "
                    "elseif (Test-Path 'C:\\Windows\\Temp\\rmm-agent.exe') { & 'C:\\Windows\\Temp\\rmm-agent.exe' stop 2>$null; & 'C:\\Windows\\Temp\\rmm-agent.exe' uninstall 2>$null } "
                    "Remove-Item -Recurse -Force 'C:\\RMMAgentCI' -ErrorAction SilentlyContinue",
                    timeout_s=60,
                )


def run_ui_cdp_test(
    *,
    api_base: str,
    session_tok: str,
    admin_pass: str,
    expect_msi: bool,
    run_dir: Path,
) -> dict:
    ui_dir = run_dir / "ui-cdp"
    ui_dir.mkdir(parents=True, exist_ok=True)
    report_path = ui_dir / "report-ui-cdp.json"
    shots_dir = ui_dir / "screenshots"
    result: dict = {"vm": "WebGUI (Chrome CDP)", "status": "fail", "report": str(report_path)}

    cmd = [
        "node",
        str(ROOT / "ci/smoke_ui_cdp.mjs"),
        "--url", api_base,
        "--email", "ci-admin@rmm.local",
        "--password", admin_pass,
        "--expect-relay",
        "--screenshots-dir", str(shots_dir),
        "--report", str(report_path),
    ]
    if session_tok:
        cmd += ["--token", session_tok]
    if expect_msi:
        cmd.append("--expect-msi")

    proc = run_cmd(cmd, check=False)
    result["smoke_exit"] = proc.returncode
    if report_path.exists():
        rep = json.loads(report_path.read_text(encoding="utf-8"))
        result["summary"] = {
            "passed": rep.get("passed", 0),
            "failed": rep.get("failed", 0),
            "skipped": rep.get("skipped", 0),
        }
        result["checks"] = rep.get("checks", [])
    result["status"] = "pass" if proc.returncode == 0 else "fail"
    return result


def main() -> int:
    ap = argparse.ArgumentParser(description="Local-only RMM CI/CD runner for the ephemeral Windows VM lab")
    ap.add_argument("--tier", choices=["fast", "full"], default="fast", help="VM matrix tier (default: fast)")
    ap.add_argument("--vms", default="", help="Explicit comma-separated VM names (overrides --tier)")
    ap.add_argument("--apps", default=DEFAULT_APPS, help=f"Comma-separated built-in app slugs to deploy (default: {DEFAULT_APPS})")
    ap.add_argument("--no-rustdesk-verify", action="store_true", help="Skip RustDesk service + JIT OTP verification")
    ap.add_argument("--ad-lab", action="store_true", help="Run full Active Directory E2E suite against DC + Member VMs")
    ap.add_argument("--ad-only", action="store_true", help="Skip non-AD VM matrix and run only --ad-lab")
    ap.add_argument("--ad-dc", default="AD Server 2025", help="Domain Controller VM name (default: AD Server 2025)")
    ap.add_argument("--ad-member", default="AD Windows 11", help="Domain Member VM name (default: AD Windows 11)")
    ap.add_argument("--ui-cdp", action="store_true", help="Run headless Chrome CDP WebGUI E2E suite against the CI console")
    ap.add_argument("--ui-only", action="store_true", help="Skip VM matrix and run only the headless Chrome CDP WebGUI suite")
    ap.add_argument("--reuse-running", action="store_true", help="Reuse already-running ephemeral VMs instead of power-cycling them")
    ap.add_argument("--use-msi", action="store_true", help="Install agent via WiX MSI (msiexec /i) instead of raw rmm-agent.exe")
    ap.add_argument("--skip-build", action="store_true", help="Skip building web/ and Go binaries")
    ap.add_argument("--skip-security", action="store_true", help="Skip Stage 0 local security scan")
    ap.add_argument("--unit-tests", action="store_true", help="Run full Go tests (-race -p 1 ./...) against CI Postgres & Valkey")
    ap.add_argument("--all-modules", action="store_true", help="Run full Go tests + Stage 2A control-plane module smoke tests")
    ap.add_argument("--skip-modules", action="store_true", help="Skip Stage 2A control-plane module smoke tests")
    args = ap.parse_args()

    run_go_tests = args.unit_tests or args.all_modules
    run_modules = (args.all_modules or not args.ui_only) and not args.skip_modules
    skip_matrix = args.ad_only or args.ui_only
    vms = [] if skip_matrix else ([v.strip() for v in args.vms.split(",") if v.strip()] if args.vms else TIERS[args.tier])
    app_slugs = [] if skip_matrix else [s.strip() for s in args.apps.split(",") if s.strip()]
    verify_rustdesk = not args.no_rustdesk_verify

    run_id = datetime.now(UTC).strftime("%Y%m%dT%H%M%SZ")
    run_dir = ROOT / "ci/artifacts" / run_id
    run_dir.mkdir(parents=True, exist_ok=True)

    # Lock fd is held for the entire run (released in the finally block below).
    lock_fd = open(LOCK_FILE, "w")  # noqa: SIM115
    try:
        fcntl.flock(lock_fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        print(f"ERROR: Another local VM CI run holds {LOCK_FILE}", file=sys.stderr)
        return 2

    srv_proc: subprocess.Popen[str] | None = None
    boot_http: http.server.ThreadingHTTPServer | None = None
    try:
        run_stage0(args.skip_build, args.skip_security, False)

        agent_exe = ROOT / "internal/server/agentbin/assets/rmm-agent-windows-amd64.exe"
        if not agent_exe.exists():
            agent_exe = ROOT / "bin/rmm-agent.exe"
        if not agent_exe.exists():
            raise RuntimeError("Windows agent binary not found; run without --skip-build")
        agent_msi = ROOT / "bin/rmm-agent-windows-amd64.msi"
        if not agent_msi.exists():
            agent_msi = ROOT / "internal/server/agentbin/assets/rmm-agent-windows-amd64.msi"
        if args.use_msi and not agent_msi.exists():
            raise RuntimeError("WiX MSI not found; run scripts/build-msi.sh first")
        boot_http = start_bootstrap_http_server(agent_exe, agent_msi if agent_msi.exists() else None)

        admin_pass = secrets.token_urlsafe(18)
        srv_proc, host_ip, session_tok, enroll_token, go_test_res = start_ci_stack(
            run_dir,
            admin_pass,
            skip_relay=args.ui_only,
            run_go_tests=run_go_tests,
        )
        api_base = f"http://127.0.0.1:{CI_ADMIN_PORT}"

        results = []
        if go_test_res is not None:
            results.append(go_test_res)

        if run_modules:
            results.append(run_module_smoke_tests(api_base=api_base, session_tok=session_tok, run_dir=run_dir))

        prewarm_apps(api_base, session_tok, app_slugs)

        log(f"=== Stage 2: Testing {len(vms)} Ephemeral Windows VM(s) ===")
        for vm in vms:
            log(f"--- Target: {vm} ---")
            r = test_single_vm(
                vm,
                api_base=api_base,
                host_ip=host_ip,
                session_tok=session_tok,
                enroll_token=enroll_token,
                app_slugs=app_slugs,
                verify_rustdesk=verify_rustdesk,
                reuse_running=args.reuse_running,
                use_msi=args.use_msi,
                run_dir=run_dir,
            )
            results.append(r)

        if args.ad_lab or args.ad_only:
            log(f"=== Stage 2B: Active Directory E2E Lab ({args.ad_dc} + {args.ad_member}) ===")
            ad_res = test_ad_pair(
                dc_vm=args.ad_dc,
                member_vm=args.ad_member,
                api_base=api_base,
                host_ip=host_ip,
                session_tok=session_tok,
                enroll_token=enroll_token,
                reuse_running=args.reuse_running,
                use_msi=args.use_msi,
                run_dir=run_dir,
            )
            results.append(ad_res)

        if args.ui_cdp or args.ui_only:
            log("=== Stage 2C: Headless Chrome CDP WebGUI E2E Suite ===")
            ui_res = run_ui_cdp_test(
                api_base=api_base,
                session_tok=session_tok,
                admin_pass=admin_pass,
                expect_msi=agent_msi.exists(),
                run_dir=run_dir,
            )
            results.append(ui_res)

        summary = {
            "run_id": run_id,
            "mode": "local-only",
            "apps": app_slugs,
            "verify_rustdesk": verify_rustdesk,
            "results": results,
            "passed_vms": sum(1 for r in results if r["status"] == "pass"),
            "failed_vms": sum(1 for r in results if r["status"] != "pass"),
        }
        (run_dir / "summary.json").write_text(json.dumps(summary, indent=2), encoding="utf-8")

        log("=== Local VM CI Summary ===")
        for r in results:
            s = r.get("summary")
            extra = f"({s['passed']} pass, {s['failed']} fail, {s['skipped']} skip)" if s else (r.get("error") or "")
            log(f"  {r['status'].upper():4}  {r['vm']:26} {extra}")
        log(f"Artifacts saved to: {run_dir}")

        return 0 if summary["failed_vms"] == 0 else 1
    finally:
        if boot_http:
            boot_http.shutdown()
            boot_http.server_close()
        if srv_proc and srv_proc.poll() is None:
            srv_proc.send_signal(signal.SIGTERM)
            try:
                srv_proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                srv_proc.kill()
        log("Tearing down isolated CI stack (docker compose -p rmmci down -v)...")
        run_cmd(["docker", "compose", "-p", COMPOSE_PROJECT, "-f", str(COMPOSE_FILE), "down", "-v"], check=False, capture=True)
        fcntl.flock(lock_fd, fcntl.LOCK_UN)
        lock_fd.close()


if __name__ == "__main__":
    sys.exit(main())
