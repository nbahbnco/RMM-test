#!/usr/bin/env python3
"""Server-side smoke tests for ONE enrolled Windows agent (stdlib only).

Drives the RMM technician API: script execution, local users scan, Local LAPS rotate + audited
reveal, BitLocker scan, and (optionally) AD directory sync. Writes a JSON report and exits non-zero
when a required check fails.

  python3 ci/smoke_api.py --api http://127.0.0.1:8090 --agent-id <uuid> --name win11-24h2 \
      [--token <session/api token>] [--expect-tpm] [--domain-joined] [--keep-laps-user] \
      [--report ci/artifacts/report-win11-24h2.json]

Check statuses: pass | fail | skip.  A 'skip' never fails the run but is recorded so the matrix of
what was actually exercised per OS stays honest.
"""
import argparse
import json
import sys
import time
import urllib.error
import urllib.request
from collections.abc import Callable
from typing import Any


class Api:
    def __init__(self, base, token=""):
        self.base = base.rstrip("/")
        self.token = token

    def call(self, method, path, body=None, timeout=30) -> tuple[int, Any]:
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(self.base + path, data=data, method=method)
        req.add_header("Content-Type", "application/json")
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
            req.add_header("Cookie", "rmm_session=" + self.token)
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                raw = r.read()
                return r.status, (json.loads(raw) if raw else {})
        except urllib.error.HTTPError as e:
            raw = e.read()
            try:
                return e.code, json.loads(raw)
            except ValueError:
                return e.code, {"error": raw.decode(errors="replace")}


def poll(fn: Callable[[], Any], timeout, interval=3) -> Any:
    end = time.time() + timeout
    last = None
    while time.time() < end:
        last = fn()
        if last:
            return last
        time.sleep(interval)
    return None


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--api", required=True)
    ap.add_argument("--agent-id", required=True)
    ap.add_argument("--name", default="target")
    ap.add_argument("--token", default="")
    ap.add_argument("--expect-tpm", action="store_true")
    ap.add_argument("--domain-joined", action="store_true")
    ap.add_argument("--keep-laps-user", action="store_true")
    ap.add_argument("--deploy-apps", default="", help="Comma-separated built-in template slugs to deploy (e.g. 7zip,notepadplusplus,rustdesk)")
    ap.add_argument("--verify-rustdesk", action="store_true", help="Verify RustDesk service, Peer ID reporting, and JIT OTP rotation")
    ap.add_argument("--report", default="")
    a = ap.parse_args()

    api = Api(a.api, a.token)
    aid = a.agent_id
    checks = []

    def record(name, status, detail: object = ""):
        checks.append({"name": name, "status": status, "detail": str(detail)[:500]})
        print(f"[{a.name}] {status.upper():5} {name} {('- ' + str(detail)[:200]) if detail else ''}")

    def wait_job(job_id, timeout=120):
        def f():
            c, j = api.call("GET", f"/api/v1/jobs/{job_id}")
            if c == 200 and j.get("status") in ("succeeded", "failed", "timed_out", "cancelled"):
                return j
            return None
        return poll(f, timeout, 2)

    # 0. agent online
    def online():
        c, ag = api.call("GET", f"/api/v1/agents/{aid}")
        return ag if c == 200 and ag.get("online") else None
    ag = poll(online, 90)
    if not ag:
        record("agent.online", "fail", "agent did not connect within 90s")
        return finish(a, checks)
    record("agent.online", "pass", f"{ag.get('hostname')} v{ag.get('agent_version')}")

    # 1. signed script execution
    c, r = api.call("POST", "/api/v1/jobs/script", {
        "agent_ids": [aid], "name": "ci-echo", "shell": "powershell", "run_as": "system",
        "body": "Write-Output ('CI_OK:' + $env:COMPUTERNAME + ':' + [Environment]::OSVersion.Version)",
        "timeout_seconds": 60,
    })
    jobs = (r.get("jobs") if isinstance(r, dict) else None) or []
    if c not in (200, 201, 202) or not jobs:
        record("script.exec", "fail", f"dispatch HTTP {c}: {r}")
    else:
        j = wait_job(jobs[0]["id"], 90)
        ok = j and j.get("status") == "succeeded" and "CI_OK:" in (j.get("stdout") or "")
        record("script.exec", "pass" if ok else "fail", (j or {}).get("stdout") or (j or {}).get("error_message"))

    # 2. Local users scan
    c, r = api.call("POST", f"/api/v1/agents/{aid}/local-users/scan")
    if c != 202:
        record("local_users.scan", "fail", f"HTTP {c}: {r}")
    else:
        def scanned():
            c2, d = api.call("GET", f"/api/v1/agents/{aid}/local-users")
            snap = (d or {}).get("snapshot") or {}
            if c2 == 200 and snap.get("scan_status") in ("ready", "failed"):
                return snap
            return None
        snap = poll(scanned, 90)
        ok = bool(snap) and snap.get("scan_status") == "ready" and len(snap.get("users") or []) > 0
        record("local_users.scan", "pass" if ok else "fail",
               f"users={len((snap or {}).get('users') or [])} err={(snap or {}).get('last_error')}")

    # 3. Local LAPS rotate + reveal (+ cleanup of the managed account)
    managed = "rmm-laps-admin"
    c, r = api.call("POST", f"/api/v1/agents/{aid}/local-laps/rotate", {"managed_username": managed})
    if c not in (200, 202):
        record("local_laps.rotate", "fail", f"HTTP {c}: {r}")
    else:
        def rotated():
            c2, st = api.call("GET", f"/api/v1/agents/{aid}/local-laps")
            if c2 != 200:
                return None
            if st.get("has_password") and not st.get("last_error"):
                return st
            if st.get("last_error"):
                return st
            return None
        st = poll(rotated, 90)
        ok = bool(st) and st.get("has_password") and not st.get("last_error")
        record("local_laps.rotate", "pass" if ok else "fail", (st or {}).get("last_error") or "rotated")
        if ok:
            c3, rev = api.call("POST", f"/api/v1/agents/{aid}/local-laps/reveal", {})
            good = c3 == 200 and len(rev.get("password") or "") >= 14
            record("local_laps.reveal", "pass" if good else "fail", f"HTTP {c3}, len={len(rev.get('password') or '')}")
        if not a.keep_laps_user:
            c4, _ = api.call("POST", f"/api/v1/agents/{aid}/local-users/action", {"username": managed, "action": "delete"})
            record("local_laps.cleanup", "pass" if c4 in (200, 202) else "fail", f"HTTP {c4}")

    # 4. BitLocker scan
    c, r = api.call("POST", f"/api/v1/agents/{aid}/bitlocker/scan")
    if c != 202:
        record("bitlocker.scan", "fail", f"HTTP {c}: {r}")
    else:
        def bl():
            c2, st = api.call("GET", f"/api/v1/agents/{aid}/bitlocker")
            if c2 == 200 and st.get("scan_status") in ("ready", "failed"):
                return st
            return None
        st = poll(bl, 120)
        ok = bool(st) and st.get("scan_status") == "ready"
        record("bitlocker.scan", "pass" if ok else "fail",
               f"compliance={(st or {}).get('compliance_state')} err={(st or {}).get('last_error')}")
        if ok and a.expect_tpm:
            record("bitlocker.tpm", "pass" if st.get("tpm_ready") else "fail", f"tpm_ready={st.get('tpm_ready')}")
        elif ok:
            record("bitlocker.tpm", "skip", "TPM not required for this target")

    # 4b. Asset inventory & security posture scan
    c, r = api.call("POST", "/api/v1/inventory/scan", {"agent_ids": [aid]})
    inv_jobs = (r.get("jobs") if isinstance(r, dict) else None) or []
    if c not in (200, 201, 202) or not inv_jobs:
        record("inventory.scan", "fail", f"HTTP {c}: {r}")
    else:
        ij = wait_job(inv_jobs[0]["id"], 120)
        if not ij or ij.get("status") != "succeeded":
            record("inventory.scan", "fail", f"status={(ij or {}).get('status')} err={(ij or {}).get('error_message') or (ij or {}).get('stderr')}")
        else:
            c2, inv_res = api.call("GET", f"/api/v1/agents/{aid}/inventory")
            inv = (inv_res or {}).get("inventory") or {}
            hw = inv.get("hardware") or {}
            disks = inv.get("disks") or []
            sw = inv.get("software") or []
            svcs = inv.get("services") or []
            ok = c2 == 200 and bool(hw.get("os_name") or hw.get("manufacturer") or hw.get("cpu_model")) and len(disks) > 0 and len(svcs) > 0
            record("inventory.scan", "pass" if ok else "fail",
                   f"os={hw.get('os_name') or '?'} disks={len(disks)} sw={len(sw)} svcs={len(svcs)}")

    # 4c. Live backstage (processes, services, filesystem)
    c_proc, r_proc = api.call("GET", f"/api/v1/agents/{aid}/backstage/processes", timeout=45)
    c_svc, r_svc = api.call("GET", f"/api/v1/agents/{aid}/backstage/services", timeout=45)
    c_fs, r_fs = api.call("GET", f"/api/v1/agents/{aid}/backstage/files?path=C%3A%5C", timeout=45)
    procs = (r_proc or {}).get("processes") if isinstance(r_proc, dict) else []
    svcs = (r_svc or {}).get("services") if isinstance(r_svc, dict) else []
    entries = (r_fs or {}).get("entries") if isinstance(r_fs, dict) else []
    has_rmm_svc = any(str(s.get("name") or "").lower() == "rmmagent" for s in (svcs or []))
    bs_ok = c_proc == 200 and len(procs or []) > 0 and c_svc == 200 and has_rmm_svc and c_fs == 200 and len(entries or []) > 0
    record(
        "backstage.live",
        "pass" if bs_ok else "fail",
        f"procs={len(procs or [])}(HTTP {c_proc}) svcs={len(svcs or [])}/RMMAgent={has_rmm_svc}(HTTP {c_svc}) fs={len(entries or [])}(HTTP {c_fs})",
    )

    # 4d. Registry policy deploy, endpoint verification, and cleanup
    probe_key = r"SOFTWARE\RMM-CI-Probe"
    c_reg, r_reg = api.call("POST", "/api/v1/registry/deploy", {
        "agent_ids": [aid],
        "module": "registry",
        "label": "CI Registry Probe",
        "custom_ops": [{
            "action": "set_value",
            "hive": "HKLM",
            "key_path": probe_key,
            "value_name": "SmokeValue",
            "value_type": "REG_DWORD",
            "value": "42",
        }],
    })
    reg_deps = (r_reg.get("deployments") if isinstance(r_reg, dict) else None) or []
    reg_dep_id = reg_deps[0].get("id") if reg_deps else ""
    if c_reg not in (200, 201, 202) or not reg_dep_id:
        record("registry.policy_apply", "fail", f"deploy HTTP {c_reg}: {r_reg}")
    else:
        def reg_done():
            c2, deps = api.call("GET", f"/api/v1/registry/deployments?agent_id={aid}")
            if c2 != 200 or not isinstance(deps, list):
                return None
            for d in deps:
                if d.get("id") == reg_dep_id and d.get("status") in ("applied", "failed"):
                    return d
            return None

        rd = poll(reg_done, 90, 2)
        applied = bool(rd) and rd.get("status") == "applied"
        verified = False
        verify_detail = ""
        if applied:
            c_v, r_v = api.call("POST", "/api/v1/jobs/script", {
                "agent_ids": [aid], "name": "ci-reg-verify", "shell": "powershell", "run_as": "system",
                "body": "$v = (Get-ItemProperty -Path 'HKLM:\\SOFTWARE\\RMM-CI-Probe' -Name 'SmokeValue' -ErrorAction Stop).SmokeValue; Write-Output ('REG_VAL=' + $v)",
                "timeout_seconds": 60,
            })
            v_jobs = (r_v.get("jobs") if isinstance(r_v, dict) else None) or []
            if c_v in (200, 201, 202) and v_jobs:
                vj = wait_job(v_jobs[0]["id"], 60)
                vout = (vj or {}).get("stdout") or ""
                verified = bool(vj) and vj.get("status") == "succeeded" and "REG_VAL=42" in vout
                verify_detail = vout.strip() or (vj or {}).get("stderr") or (vj or {}).get("error_message")
            else:
                verify_detail = f"verify dispatch HTTP {c_v}"

            # Clean up probe registry key via registry deploy delete_key
            c_del, r_del = api.call("POST", "/api/v1/registry/deploy", {
                "agent_ids": [aid],
                "module": "registry",
                "label": "CI Registry Probe Cleanup",
                "custom_ops": [{"action": "delete_key", "hive": "HKLM", "key_path": probe_key}],
            })
            del_deps = (r_del.get("deployments") if isinstance(r_del, dict) else None) or []
            if c_del in (200, 201, 202) and del_deps:
                del_id = del_deps[0].get("id")
                poll(lambda: next((d for d in (api.call("GET", f"/api/v1/registry/deployments?agent_id={aid}")[1] or []) if isinstance(d, dict) and d.get("id") == del_id and d.get("status") in ("applied", "failed")), None), 60, 2)
                api.call("DELETE", f"/api/v1/registry/deployments/{del_id}")
        api.call("DELETE", f"/api/v1/registry/deployments/{reg_dep_id}")
        record(
            "registry.policy_apply",
            "pass" if (applied and verified) else "fail",
            f"status={(rd or {}).get('status')} {verify_detail or (rd or {}).get('last_error')}",
        )

    # 4e. Windows Updates scan (skip cleanly if upstream WU is unreachable in lab VM)
    c_wu, r_wu = api.call("POST", "/api/v1/windows-updates/scan", {"agent_ids": [aid]})
    wu_jobs = (r_wu.get("jobs") if isinstance(r_wu, dict) else None) or []
    if c_wu not in (200, 201, 202) or not wu_jobs:
        record("windows_updates.scan", "fail", f"HTTP {c_wu}: {r_wu}")
    else:
        wuj = wait_job(wu_jobs[0]["id"], 180)
        if wuj and wuj.get("status") == "succeeded":
            c2, wust = api.call("GET", f"/api/v1/agents/{aid}/windows-updates")
            st_obj = (wust or {}).get("state") or {}
            record("windows_updates.scan", "pass" if c2 == 200 else "fail",
                   f"pending={st_obj.get('pending_count', 0)} security={st_obj.get('security_count', 0)} reboot={st_obj.get('reboot_pending', False)}")
        else:
            err_txt = str((wuj or {}).get("error_message") or (wuj or {}).get("stderr") or (wuj or {}).get("stdout") or "timeout")
            offline_hints = (
                "0x8024402c", "0x80072ee7", "0x80244022", "0x80240438", "0x80072efd",
                "0x8024401c", "0x80072f8f", "0x8024402f", "0x800b0109", "0x8024500c",
                "timeout", "could not connect", "name could not be resolved", "offline", "timed out",
            )
            if not wuj or any(h in err_txt.lower() for h in offline_hints):
                record("windows_updates.scan", "skip", f"WUA upstream unreachable/slow in lab VM: {err_txt[:160]}")
            else:
                record("windows_updates.scan", "fail", f"status={wuj.get('status')} err={err_txt[:200]}")

    # 5. AD (only for domain-joined / DC targets)
    if a.domain_joined:
        c, r = api.call("GET", "/api/v1/jit-ad/configs")
        record("ad.connector_available", "pass" if c == 200 and r else "fail", f"HTTP {c}")
        org = (ag or {}).get("org_id")
        c, r = api.call("POST", "/api/v1/ad/directory/sync", {"org_id": org})
        if c == 202:
            def synced():
                c2, d = api.call("GET", f"/api/v1/ad/directory?org_id={org}")
                if c2 == 200 and d.get("sync_status") in ("ready", "failed"):
                    return d
                return None
            d = poll(synced, 180)
            ok = bool(d) and d.get("sync_status") == "ready"
            record("ad.directory_sync", "pass" if ok else "fail",
                   f"users={len((d or {}).get('users') or [])} err={(d or {}).get('last_error')}")
        else:
            record("ad.directory_sync", "fail", f"HTTP {c}: {r}")
    else:
        record("ad.directory_sync", "skip", "target is not domain-joined (needs a Domain Controller)")

    # 6. Stateful application deployments from built-in YAML catalog templates
    app_slugs = [s.strip() for s in (a.deploy_apps or "").split(",") if s.strip()]
    if app_slugs:
        c_pkgs, existing_pkgs = api.call("GET", "/api/v1/packages")
        pkgs_by_slug = {}
        if c_pkgs == 200 and isinstance(existing_pkgs, list):
            for p in existing_pkgs:
                sl = (p.get("template_slug") or "").strip().lower()
                if sl and sl not in pkgs_by_slug:
                    pkgs_by_slug[sl] = p

        for slug in app_slugs:
            pkg = pkgs_by_slug.get(slug.lower())
            if not pkg:
                c_inst, inst_res = api.call(
                    "POST",
                    f"/api/v1/templates/{slug}/instantiate",
                    {"version_mode": "latest"},
                    timeout=240,
                )
                if c_inst in (200, 201) and isinstance(inst_res, dict) and inst_res.get("id"):
                    pkg = inst_res
                    pkgs_by_slug[slug.lower()] = pkg
                else:
                    record(f"app.deploy.{slug}", "fail", f"instantiate HTTP {c_inst}: {inst_res}")
                    continue

            c_dep, dep_res = api.call("POST", "/api/v1/deployments", {
                "agent_ids": [aid],
                "package_id": pkg["id"],
                "force_install": False,
                "max_attempts": 3,
            })
            deps = (dep_res.get("deployments") if isinstance(dep_res, dict) else None) or []
            if c_dep not in (200, 201) or not deps:
                record(f"app.deploy.{slug}", "fail", f"assign HTTP {c_dep}: {dep_res}")
                continue

            dep_id = deps[0]["id"]
            def dep_done(dep_id=dep_id):
                c2, d = api.call("GET", f"/api/v1/deployments/{dep_id}")
                if c2 == 200 and d.get("status") in ("installed", "failed"):
                    return d
                return None

            final_dep = poll(dep_done, 300, interval=3)
            ok = bool(final_dep) and final_dep.get("status") == "installed"
            detail = (
                f"v{(final_dep or {}).get('installed_version') or pkg.get('version')} "
                f"attempts={(final_dep or {}).get('attempts')}"
                if ok
                else f"status={(final_dep or {}).get('status') or 'timeout'} err={(final_dep or {}).get('last_error')}"
            )
            record(f"app.deploy.{slug}", "pass" if ok else "fail", detail)

    # 7. RustDesk self-hosted relay, bundled install, direct-launch URI & JIT OTP verification
    if a.verify_rustdesk:
        # 7a. Verify control plane self-hosted relay config & bundled MSI metadata
        c_cfg, rd_cfg = api.call("GET", "/api/v1/rustdesk/config")
        cfg_ok = (
            c_cfg == 200
            and isinstance(rd_cfg, dict)
            and bool(rd_cfg.get("enabled"))
            and bool(rd_cfg.get("host"))
            and bool(rd_cfg.get("key"))
            and bool(rd_cfg.get("config_string"))
            and bool(rd_cfg.get("config_uri"))
            and bool(rd_cfg.get("installer_available"))
        )
        record(
            "rustdesk.relay_config",
            "pass" if cfg_ok else "fail",
            f"host={rd_cfg.get('host')} key={(rd_cfg.get('key') or '')[:14]}... msi={rd_cfg.get('installer_filename')} sidecar={rd_cfg.get('installer_sidecar')}"
            if isinstance(rd_cfg, dict)
            else f"HTTP {c_cfg}: {rd_cfg}",
        )

        # 7b. Verify bundled binary (sidecar or vanilla), service, and Peer ID directly on endpoint
        # (Wait up to 60s in case post-MSI background RustDesk installation is still finishing.)
        rd_check_ps = (
            "$cands = @(\n"
            "  @{ Exe='C:\\Program Files\\RMMRustDesk\\rmm-rustdesk.exe'; Svc='RMMRustDesk' },\n"
            "  @{ Exe='C:\\Program Files\\RMMRustDesk\\RMMRustDesk.exe';  Svc='RMMRustDesk' },\n"
            "  @{ Exe='C:\\Program Files\\RustDesk\\rustdesk.exe';        Svc='RustDesk' }\n"
            ")\n"
            "$chosen = $null\n"
            "for ($w=0; $w -lt 30; $w++) {\n"
            "  foreach ($c in $cands) { if (Test-Path $c.Exe) { $chosen = $c; break } }\n"
            "  if ($chosen) { break }\n"
            "  Start-Sleep -Seconds 2\n"
            "}\n"
            "if (-not $chosen) { Write-Error 'rustdesk binary missing after 60s wait'; exit 1 }\n"
            "$rd = $chosen.Exe; $svcName = $chosen.Svc\n"
            "$svc = $null\n"
            "for ($w=0; $w -lt 15; $w++) {\n"
            "  $svc = Get-Service -Name $svcName -ErrorAction SilentlyContinue\n"
            "  if ($svc) { break }\n"
            "  Start-Sleep -Seconds 2\n"
            "}\n"
            "if (-not $svc) { Write-Error ('service missing: ' + $svcName); exit 2 }\n"
            "if ($svc.Status -ne 'Running') { Start-Service -Name $svcName -ErrorAction SilentlyContinue; Start-Sleep -Seconds 3; $svc.Refresh() }\n"
            "$peer = ''\n"
            "for ($i=0; $i -lt 15; $i++) {\n"
            "  $peer = (& $rd --get-id 2>$null | Out-String).Trim()\n"
            "  if ($peer -match '^[0-9]{6,}$') { break }\n"
            "  Start-Sleep -Seconds 2\n"
            "}\n"
            "Write-Output ('RD_SVC=' + $svcName + ':' + $svc.Status + ';RD_ID=' + $peer)\n"
            "if ($svc.Status -ne 'Running' -or -not ($peer -match '^[0-9]{6,}$')) { exit 3 }\n"
        )
        c_s, r_s = api.call("POST", "/api/v1/jobs/script", {
            "agent_ids": [aid],
            "name": "ci-rustdesk-verify",
            "shell": "powershell",
            "run_as": "system",
            "body": rd_check_ps,
            "timeout_seconds": 120,
        })
        s_jobs = (r_s.get("jobs") if isinstance(r_s, dict) else None) or []
        if c_s not in (200, 201, 202) or not s_jobs:
            record("rustdesk.service_and_id", "fail", f"dispatch HTTP {c_s}: {r_s}")
        else:
            sj = wait_job(s_jobs[0]["id"], 130)
            out_s = (sj or {}).get("stdout") or ""
            ok_s = bool(sj) and sj.get("status") == "succeeded" and ":Running;RD_ID=" in out_s
            record("rustdesk.service_and_id", "pass" if ok_s else "fail",
                   out_s.strip() or (sj or {}).get("stderr") or (sj or {}).get("error_message"))

        # 7c. Confirm agent heartbeat populates rustdesk_id on control plane (before JIT so launch_uri has peer_id)
        def has_rd_id():
            c2, a2 = api.call("GET", f"/api/v1/agents/{aid}")
            if c2 == 200 and (a2.get("rustdesk_id") or "").strip():
                return a2.get("rustdesk_id").strip()
            return None

        rd_reported = poll(has_rd_id, 40, interval=3)
        record("rustdesk.agent_heartbeat_id", "pass" if rd_reported else "fail",
               f"rustdesk_id={rd_reported}" if rd_reported else "agent did not report rustdesk_id within 40s")

        # 7d. Trigger RustDesk JIT OTP rotation + direct launch URI with host, key & password + OTP redaction
        c_jit, jit = api.call("POST", f"/api/v1/agents/{aid}/rustdesk-jit", {})
        if c_jit != 200 or not isinstance(jit, dict) or not jit.get("job_id") or len(jit.get("ephemeral_otp") or "") < 16:
            record("rustdesk.jit_otp", "fail", f"HTTP {c_jit}: {jit}")
        else:
            otp = jit.get("ephemeral_otp") or ""
            uri = jit.get("launch_uri") or ""
            srv_host = jit.get("server_host") or ""
            uri_ok = (
                uri.startswith("rustdesk://")
                and f"@{srv_host}?key=" in uri
                and f"&password={otp}" in uri
                and bool(jit.get("config_uri"))
            )
            record(
                "rustdesk.direct_launch_uri",
                "pass" if uri_ok else "fail",
                f"uri={uri[:64]}..." if uri_ok else f"unexpected launch_uri={uri!r} host={srv_host!r}",
            )

            jj = wait_job(jit["job_id"], 60)
            jout = (jj or {}).get("stdout") or ""
            peer_ok = "RUSTDESK_ID=" in jout and len(jout.split("RUSTDESK_ID=", 1)[1].strip()) >= 6
            ok_j = bool(jj) and jj.get("status") == "succeeded" and peer_ok
            record("rustdesk.jit_otp", "pass" if ok_j else "fail",
                   f"otp_len={len(otp)} {jout.strip()}" if ok_j
                   else f"status={(jj or {}).get('status')} out={jout.strip()} err={(jj or {}).get('stderr') or (jj or {}).get('error_message')}")

            # Verify RMM_RD_OTP is redacted in persisted job record
            c_job, job_rec = api.call("GET", f"/api/v1/jobs/{jit['job_id']}")
            raw_job = json.dumps(job_rec or {})
            redacted_ok = c_job == 200 and "***REDACTED***" in raw_job and otp not in raw_job
            record(
                "rustdesk.otp_redacted",
                "pass" if redacted_ok else "fail",
                "RMM_RD_OTP redacted in persisted jobs.payload" if redacted_ok else "OTP leaked or missing redaction marker in job record",
            )

            # Verify auto-scrub metadata + immediate manual OTP scrub endpoint
            scrub_meta_ok = bool(jit.get("auto_scrub")) and bool(jit.get("expires_at")) and (jit.get("ttl_minutes") or 0) > 0
            c_scr, scr = api.call("POST", f"/api/v1/agents/{aid}/rustdesk-jit/scrub", {})
            if c_scr != 200 or not isinstance(scr, dict) or not scr.get("job_id"):
                record("rustdesk.otp_scrub", "fail", f"HTTP {c_scr}: {scr}")
            else:
                sj2 = wait_job(scr["job_id"], 60)
                sout2 = (sj2 or {}).get("stdout") or ""
                ok_scr = scrub_meta_ok and bool(sj2) and sj2.get("status") == "succeeded" and "RUSTDESK_OTP_SCRUBBED=true" in sout2
                record(
                    "rustdesk.otp_scrub",
                    "pass" if ok_scr else "fail",
                    f"ttl={jit.get('ttl_minutes')}m {sout2.strip()}" if ok_scr else f"meta_ok={scrub_meta_ok} status={(sj2 or {}).get('status')} out={sout2.strip()}",
                )

    return finish(a, checks)


def finish(a, checks):
    failed = [c for c in checks if c["status"] == "fail"]
    report = {
        "target": a.name, "agent_id": a.agent_id,
        "passed": sum(c["status"] == "pass" for c in checks),
        "failed": len(failed), "skipped": sum(c["status"] == "skip" for c in checks),
        "checks": checks,
    }
    if a.report:
        import os
        os.makedirs(os.path.dirname(a.report) or ".", exist_ok=True)
        with open(a.report, "w") as f:
            json.dump(report, f, indent=2)
    print(f"[{a.name}] summary: {report['passed']} passed, {report['failed']} failed, {report['skipped']} skipped")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
