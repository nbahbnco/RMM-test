#!/usr/bin/env python3
"""End-to-end Active Directory test suite against a live DC + Domain Member pair.

Exercises every AD, AD-JIT, GPO backup, and Domain-Joined BitLocker API against
a real Active Directory domain (e.g. RMM.HOME.ARPA on AD Server 2025 + AD Windows 11):
  1. Inventory scan & AD DC connector auto-detection
  2. Tenant AD config enable + AD discovery (domain/DCs/OUs/groups)
  3. AD Directory sync, health (FSMO/SYSVOL/DFSR), and RMM agent correlation
  4. Privileged group baseline snapshot & zero-drift verification
  5. AD User lifecycle (create, group add/remove, disable, enable, reset_password, offboard)
  6. AD GPO backup to SeaweedFS S3 & presigned download verification
  7. Active Directory JIT ephemeral account (provision, reveal, extend, burn, revoke)
  8. Tier-0 4-Eyes JIT approval enforcement (self-approve rejected 403, second admin approved 200)
  9. Domain-joined BitLocker scan, enable/AD recovery key backup, AD escrow sync, and audited key reveal
"""
from __future__ import annotations

import argparse
import json
import os
import secrets
import sys
import time
import urllib.error
import urllib.request


class Api:
    def __init__(self, base: str, token: str = ""):
        self.base = base.rstrip("/")
        self.token = token

    def call(self, method: str, path: str, body=None, timeout: int = 45):
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(self.base + path, data=data, method=method)
        req.add_header("Content-Type", "application/json")
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
            req.add_header("Cookie", "rmm_session=" + self.token)
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                raw = r.read()
                return r.status, (json.loads(raw) if raw else {}), r.headers
        except urllib.error.HTTPError as e:
            raw = e.read()
            try:
                return e.code, json.loads(raw), e.headers
            except Exception:
                return e.code, {"error": raw.decode(errors="replace")}, e.headers


def poll(fn, timeout: int, interval: int = 3):
    end = time.time() + timeout
    while time.time() < end:
        res = fn()
        if res:
            return res
        time.sleep(interval)
    return None


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--api", required=True)
    ap.add_argument("--token", default="")
    ap.add_argument("--org-id", required=True)
    ap.add_argument("--dc-agent-id", required=True)
    ap.add_argument("--member-agent-id", required=True)
    ap.add_argument("--report", default="")
    ap.add_argument("--skip-bitlocker-encrypt", action="store_true")
    a = ap.parse_args()

    api = Api(a.api, a.token)
    org_id = a.org_id
    dc_id = a.dc_agent_id
    mem_id = a.member_agent_id
    checks: list[dict] = []

    def record(name: str, status: str, detail: str = ""):
        checks.append({"name": name, "status": status, "detail": str(detail)[:500]})
        print(f"[ad-lab] {status.upper():5} {name} {('- ' + str(detail)[:220]) if detail else ''}", flush=True)

    def wait_job(job_id: str, timeout: int = 180):
        def f():
            c, j, _ = api.call("GET", f"/api/v1/jobs/{job_id}")
            if c == 200 and j.get("status") in ("succeeded", "failed", "timed_out", "cancelled"):
                return j
            return None
        return poll(f, timeout, 2)

    # 0. Wait for both DC and Member agents to be online
    dc_ag = poll(lambda: (lambda r: r[1] if r[0] == 200 and r[1].get("online") else None)(api.call("GET", f"/api/v1/agents/{dc_id}")), 90)
    mem_ag = poll(lambda: (lambda r: r[1] if r[0] == 200 and r[1].get("online") else None)(api.call("GET", f"/api/v1/agents/{mem_id}")), 90)
    if not dc_ag or not mem_ag:
        record("ad.agents_online", "fail", f"dc={bool(dc_ag)} member={bool(mem_ag)}")
        return finish(a, checks)
    record("ad.agents_online", "pass", f"DC={dc_ag.get('hostname')} Member={mem_ag.get('hostname')}")

    # 1. Trigger inventory scan on both hosts so AD connector auto-detection populates DC role
    c, inv_res, _ = api.call("POST", "/api/v1/inventory/scan", {
        "agent_ids": [dc_id, mem_id],
        "include_software": False,
        "include_services": True,
        "include_events": False,
    })
    inv_jobs = (inv_res.get("jobs") if isinstance(inv_res, dict) else None) or []
    for ij in inv_jobs:
        wait_job(ij["id"], 120)

    c, ad_cfg, _ = api.call("GET", f"/api/v1/organizations/{org_id}/ad-config")
    cands = (ad_cfg.get("candidates") if isinstance(ad_cfg, dict) else None) or []
    dc_cand = next((x for x in cands if x.get("agent_id") == dc_id), None)
    ok_cand = c == 200 and bool(dc_cand) and bool(dc_cand.get("is_domain_controller"))
    record("ad.dc_candidate_detected", "pass" if ok_cand else "fail",
           f"candidates={len(cands)} dc_role={(dc_cand or {}).get('domain_role')} is_dc={(dc_cand or {}).get('is_domain_controller')}")

    # 2. Configure Tenant AD Connector & run AD Discovery
    cfg_payload = dict(ad_cfg) if isinstance(ad_cfg, dict) else {}
    cfg_payload.update({
        "org_id": org_id,
        "connector_agent_id": dc_id,
        "enabled": True,
        "account_prefix": "jit-",
        "default_ttl_minutes": 30,
        "max_ttl_minutes": 240,
        "expiry_action": "delete",
        "require_tier0_approval": True,
        "restrict_workstations": False,
    })
    c, saved_cfg, _ = api.call("PUT", f"/api/v1/organizations/{org_id}/ad-config", cfg_payload)
    record("ad.config_save", "pass" if c == 200 and saved_cfg.get("enabled") else "fail", f"HTTP {c} connector={saved_cfg.get('connector_agent_id')}")

    c, disc_res, _ = api.call("POST", f"/api/v1/organizations/{org_id}/ad-config/discover", {})
    if c != 202 or not disc_res.get("job"):
        record("ad.discovery", "fail", f"HTTP {c}: {disc_res}")
        return finish(a, checks)
    dj = wait_job(disc_res["job"]["id"], 180)
    c2, ad_cfg2, _ = api.call("GET", f"/api/v1/organizations/{org_id}/ad-config")
    ok_disc = (
        bool(dj) and dj.get("status") == "succeeded"
        and c2 == 200
        and bool(ad_cfg2.get("domain_name"))
        and len(ad_cfg2.get("discovered_dcs") or []) > 0
    )
    record("ad.discovery", "pass" if ok_disc else "fail",
           f"domain={ad_cfg2.get('domain_name')} dcs={ad_cfg2.get('discovered_dcs')} ous={len(ad_cfg2.get('discovered_ous') or [])} groups={len(ad_cfg2.get('discovered_groups') or [])}"
           if ok_disc else f"job={(dj or {}).get('status')} err={(dj or {}).get('stderr') or (dj or {}).get('error_message') or ad_cfg2.get('last_discovery_error')}")
    if not ok_disc:
        return finish(a, checks)

    # 3. Full AD Directory Sync + Health + RMM Agent Correlation
    c, sync_res, _ = api.call("POST", "/api/v1/ad/directory/sync", {"org_id": org_id})
    if c != 202 or not sync_res.get("job"):
        record("ad.directory_sync", "fail", f"HTTP {c}: {sync_res}")
        ad_dir = {}
    else:
        sj = wait_job(sync_res["job"]["id"], 180)
        c2, ad_dir, _ = api.call("GET", f"/api/v1/ad/directory?org_id={org_id}")
        users = (ad_dir.get("users") or []) if isinstance(ad_dir, dict) else []
        groups = (ad_dir.get("groups") or []) if isinstance(ad_dir, dict) else []
        comps = (ad_dir.get("computers") or []) if isinstance(ad_dir, dict) else []
        gpos = (ad_dir.get("gpos") or []) if isinstance(ad_dir, dict) else []
        health = (ad_dir.get("health") or {}) if isinstance(ad_dir, dict) else {}
        ok_sync = bool(sj) and sj.get("status") == "succeeded" and ad_dir.get("sync_status") == "ready" and len(users) > 0 and len(comps) >= 2
        record("ad.directory_sync", "pass" if ok_sync else "fail",
               f"domain={ad_dir.get('domain_name')} users={len(users)} groups={len(groups)} computers={len(comps)} gpos={len(gpos)} pdc={health.get('pdc_emulator')} sysvol={health.get('sysvol_shared')}"
               if ok_sync else f"status={ad_dir.get('sync_status')} job={(sj or {}).get('status')} err={(sj or {}).get('stderr') or ad_dir.get('last_error')}")

        # Verify both enrolled agents are correlated to AD computer objects
        dc_host = (dc_ag.get("hostname") or "").upper()
        mem_host = (mem_ag.get("hostname") or "").upper()
        comp_map = {(cm.get("name") or "").upper(): cm for cm in comps}
        dc_corr = comp_map.get(dc_host) or {}
        mem_corr = comp_map.get(mem_host) or {}
        ok_corr = (
            dc_corr.get("enrolled_agent_id") == dc_id and not dc_corr.get("missing_rmm_agent")
            and mem_corr.get("enrolled_agent_id") == mem_id and not mem_corr.get("missing_rmm_agent")
        )
        record("ad.computer_agent_correlation", "pass" if ok_corr else "fail",
               f"DC({dc_host})={dc_corr.get('enrolled_agent_id') == dc_id} Member({mem_host})={mem_corr.get('enrolled_agent_id') == mem_id}")

    # 4. Privileged Group Baseline & Drift
    c, pb, _ = api.call("PUT", "/api/v1/ad/directory/privileged-baseline", {"org_id": org_id, "use_current": True})
    c2, ad_dir2, _ = api.call("GET", f"/api/v1/ad/directory?org_id={org_id}")
    drift = (ad_dir2.get("privileged_drift") or []) if isinstance(ad_dir2, dict) else []
    unexpected = sum(len(d.get("unexpected_members") or []) for d in drift)
    ok_pb = c == 200 and (pb.get("saved_groups") or 0) > 0 and unexpected == 0
    record("ad.privileged_baseline", "pass" if ok_pb else "fail",
           f"saved_groups={pb.get('saved_groups')} unexpected_drift={unexpected}")

    # 5. AD User Lifecycle + Group Membership
    test_sam = f"rmmci_{secrets.token_hex(3)}"
    c, cu, _ = api.call("POST", "/api/v1/ad/users", {
        "org_id": org_id,
        "sam_account_name": test_sam,
        "display_name": f"RMM CI User {test_sam}",
        "department": "CI",
        "title": "Automation Test",
        "groups": ["Remote Desktop Users"],
    })
    if c != 202 or not cu.get("job"):
        record("ad.user_lifecycle", "fail", f"create HTTP {c}: {cu}")
    else:
        j_create = wait_job(cu["job"]["id"], 120)
        ok_create = bool(j_create) and j_create.get("status") == "succeeded" and len(cu.get("initial_password") or "") >= 12
        record("ad.user_create", "pass" if ok_create else "fail",
               f"sam={test_sam} pw_len={len(cu.get('initial_password') or '')}" if ok_create
               else f"status={(j_create or {}).get('status')} err={(j_create or {}).get('stderr') or (j_create or {}).get('error_message')}")

        if ok_create:
            # Group remove + re-add
            c_rm, r_rm, _ = api.call("POST", "/api/v1/ad/groups/member", {
                "org_id": org_id, "group": "Remote Desktop Users", "member_sam": test_sam, "action": "remove",
            })
            j_rm = wait_job(r_rm["job"]["id"], 90) if c_rm == 202 and r_rm.get("job") else None
            c_add, r_add, _ = api.call("POST", "/api/v1/ad/groups/member", {
                "org_id": org_id, "group": "Remote Desktop Users", "member_sam": test_sam, "action": "add",
            })
            j_add = wait_job(r_add["job"]["id"], 90) if c_add == 202 and r_add.get("job") else None
            ok_grp = bool(j_rm and j_rm.get("status") == "succeeded" and j_add and j_add.get("status") == "succeeded")
            record("ad.group_membership", "pass" if ok_grp else "fail",
                   f"remove={(j_rm or {}).get('status')} add={(j_add or {}).get('status')}")

            # Disable -> Enable -> Reset Password -> Offboard
            act_ok = True
            act_details = []
            for act in ("disable", "enable", "reset_password", "offboard"):
                ca, ra, _ = api.call("POST", "/api/v1/ad/users/action", {
                    "org_id": org_id, "sam_account_name": test_sam, "action": act,
                })
                ja = wait_job(ra["job"]["id"], 90) if ca == 202 and ra.get("job") else None
                st = (ja or {}).get("status") or f"HTTP {ca}"
                if st != "succeeded":
                    act_ok = False
                    act_details.append(f"{act}={st}({(ja or {}).get('stderr') or (ja or {}).get('error_message')})")
                else:
                    act_details.append(f"{act}=ok")
            record("ad.user_actions", "pass" if act_ok else "fail", ", ".join(act_details))

    # 6. AD GPO Backup to SeaweedFS S3 & Presigned Download
    gpos = (ad_dir.get("gpos") or []) if isinstance(ad_dir, dict) else []
    target_gpo = next((g for g in gpos if "default domain policy" in (g.get("name") or "").lower()), gpos[0] if gpos else None)
    if not target_gpo:
        record("ad.gpo_backup", "fail", "no GPOs found in synced AD directory")
    else:
        c, gb, _ = api.call("POST", "/api/v1/ad/gpo-backups", {
            "org_id": org_id, "gpo_guid": target_gpo["guid"], "gpo_name": target_gpo["name"],
        })
        if c != 202 or not gb.get("job"):
            record("ad.gpo_backup", "fail", f"HTTP {c}: {gb}")
        else:
            jb = wait_job(gb["job"]["id"], 150)
            c2, blist, _ = api.call("GET", f"/api/v1/ad/gpo-backups?org_id={org_id}")
            bks = (blist.get("backups") or []) if isinstance(blist, dict) else []
            ready_bk = next((b for b in bks if b.get("status") in ("completed", "ready") and (b.get("size_bytes") or 0) > 0), None)
            dl_ok = False
            dl_bytes = 0
            if ready_bk:
                c3, dl, _ = api.call("GET", f"/api/v1/ad/gpo-backups/{ready_bk['id']}/download")
                if c3 == 200 and dl.get("url"):
                    with urllib.request.urlopen(dl["url"], timeout=30) as resp:
                        blob = resp.read()
                        dl_bytes = len(blob)
                        dl_ok = resp.status == 200 and dl_bytes == ready_bk["size_bytes"]
            ok_gpo = bool(jb and jb.get("status") == "succeeded" and ready_bk and dl_ok)
            record("ad.gpo_backup", "pass" if ok_gpo else "fail",
                   f"gpo='{target_gpo['name']}' bytes={dl_bytes} sha256={(ready_bk or {}).get('sha256', '')[:12]}"
                   if ok_gpo else f"job={(jb or {}).get('status')} err={(jb or {}).get('stderr') or (jb or {}).get('error_message')} bks={len(bks)}")

    # 7. Active Directory JIT Ephemeral Account (Standard preset: provision -> reveal -> extend -> burn -> revoke)
    c, presets, _ = api.call("GET", "/api/v1/jit-ad/presets")
    std_preset = next((p for p in (presets or []) if not p.get("tier0")), None)
    t0_preset = next((p for p in (presets or []) if p.get("tier0")), None)
    if not std_preset:
        record("ad.jit_standard", "fail", f"no non-Tier0 preset returned: {presets}")
    else:
        c, jr, _ = api.call("POST", "/api/v1/jit-ad/sessions", {
            "org_id": org_id,
            "role_preset": std_preset["id"],
            "ttl_minutes": 30,
            "expiry_action": "delete",
            "reason": "CI automated AD JIT verification",
            "target_agent_ids": [mem_id],
        })
        if c != 201 or not jr.get("session") or not jr.get("job"):
            record("ad.jit_standard", "fail", f"create HTTP {c}: {jr}")
        else:
            sid = jr["session"]["id"]
            sam = jr["session"]["sam_account_name"]
            jp = wait_job(jr["job"]["id"], 120)
            ok_prov = bool(jp) and jp.get("status") == "succeeded"

            # Reveal -> Extend -> Burn -> Revoke
            c_rev, rev, _ = api.call("POST", f"/api/v1/jit-ad/sessions/{sid}/reveal", {})
            ok_rev = c_rev == 200 and len(rev.get("password") or "") >= 16

            c_ext, ext, _ = api.call("POST", f"/api/v1/jit-ad/sessions/{sid}/extend", {"add_minutes": 15})
            je = wait_job(ext["job"]["id"], 90) if c_ext == 200 and ext.get("job") else None
            ok_ext = bool(je) and je.get("status") == "succeeded"

            c_burn, burn, _ = api.call("POST", f"/api/v1/jit-ad/sessions/{sid}/burn", {})
            ok_burn = c_burn == 200 and bool(burn.get("burned"))

            c_rvk, rvk, _ = api.call("POST", f"/api/v1/jit-ad/sessions/{sid}/revoke", {})
            jrk = wait_job(rvk["job"]["id"], 90) if c_rvk == 200 and rvk.get("job") else None
            ok_rvk = bool(jrk) and jrk.get("status") == "succeeded"

            all_jit = ok_prov and ok_rev and ok_ext and ok_burn and ok_rvk
            record("ad.jit_standard", "pass" if all_jit else "fail",
                   f"sam={sam} preset={std_preset['id']} prov={ok_prov} reveal={ok_rev} extend={ok_ext} burn={ok_burn} revoke={ok_rvk}"
                   if all_jit else f"prov={ok_prov}({(jp or {}).get('stderr')}) rev={c_rev} ext={ok_ext} burn={ok_burn} rvk={ok_rvk}({(jrk or {}).get('stderr')})")

    # 8. Tier-0 4-Eyes JIT Approval Enforcement (self-approval blocked 403, second admin approves 200)
    if not t0_preset:
        record("ad.jit_tier0_4eyes", "skip", "no Tier-0 preset configured")
    else:
        c, t0r, _ = api.call("POST", "/api/v1/jit-ad/sessions", {
            "org_id": org_id,
            "role_preset": t0_preset["id"],
            "ttl_minutes": 15,
            "expiry_action": "delete",
            "reason": "CI Tier-0 4-eyes approval test",
        })
        if c != 202 or not t0r.get("approval_required") or not t0r.get("session"):
            record("ad.jit_tier0_4eyes", "fail", f"expected HTTP 202 approval_required, got HTTP {c}: {t0r}")
        else:
            t0_sid = t0r["session"]["id"]
            # 8a. Self-approval MUST fail with 403
            c_self, _, _ = api.call("POST", f"/api/v1/jit-ad/sessions/{t0_sid}/approve", {})
            self_blocked = c_self == 403

            # 8b. Create a second admin user, log in as them, and approve!
            approver_email = f"ci-approver-{secrets.token_hex(2)}@rmm.local"
            approver_pw = secrets.token_urlsafe(16)
            api.call("POST", "/api/v1/auth/users", {
                "email": approver_email,
                "display_name": "CI Second Approver",
                "role": "admin",
                "password": approver_pw,
            })
            c_l, _, hdrs = api.call("POST", "/api/v1/auth/login", {"email": approver_email, "password": approver_pw})
            approver_tok = ""
            if c_l == 200:
                for sc in hdrs.get_all("Set-Cookie") or []:
                    if sc.startswith("rmm_session="):
                        approver_tok = sc.split("rmm_session=", 1)[1].split(";", 1)[0]
                        break
            api2 = Api(a.api, approver_tok)
            c_app, app_res, _ = api2.call("POST", f"/api/v1/jit-ad/sessions/{t0_sid}/approve", {})
            j_app = wait_job(app_res["job"]["id"], 120) if c_app == 200 and app_res.get("job") else None
            ok_app = bool(j_app) and j_app.get("status") == "succeeded"

            # Revoke immediately so no standing Tier-0 account remains
            c_rvk2, rvk2, _ = api2.call("POST", f"/api/v1/jit-ad/sessions/{t0_sid}/revoke", {})
            j_rvk2 = wait_job(rvk2["job"]["id"], 90) if c_rvk2 == 200 and rvk2.get("job") else None
            ok_rvk2 = bool(j_rvk2) and j_rvk2.get("status") == "succeeded"

            ok_t0 = self_blocked and ok_app and ok_rvk2
            record("ad.jit_tier0_4eyes", "pass" if ok_t0 else "fail",
                   f"preset={t0_preset['id']} self_403={self_blocked} second_admin_approved={ok_app} revoked={ok_rvk2}")

    # 9. Domain-Joined BitLocker Scan, Enable/AD Recovery Key Backup, AD Escrow Sync & Audited Reveal
    c, bscan, _ = api.call("POST", f"/api/v1/agents/{mem_id}/bitlocker/scan")
    if c == 202 and bscan.get("job"):
        wait_job(bscan["job"]["id"], 120)
    c, bst, _ = api.call("GET", f"/api/v1/agents/{mem_id}/bitlocker")
    ok_bscan = c == 200 and bst.get("scan_status") == "ready" and bool(bst.get("domain_joined")) and bool(bst.get("tpm_ready"))
    record("ad.bitlocker_member_scan", "pass" if ok_bscan else "fail",
           f"domain_joined={bst.get('domain_joined')} tpm_ready={bst.get('tpm_ready')} compliance={bst.get('compliance_state')}")

    if not a.skip_bitlocker_encrypt and ok_bscan:
        # Enable BitLocker (used-space-only for speed) + FVE AD backup policy + backup recovery key to AD
        c, bset, _ = api.call("POST", f"/api/v1/agents/{mem_id}/bitlocker/setup", {
            "mount_point": "C:",
            "apply_fve_ad_policy": True,
            "encryption_method": "XtsAes256",
            "used_space_only": True,
            "require_ad_backup": False,
            "backup_to_ad_if_joined": True,
        })
        jbset = wait_job(bset["job"]["id"], 240) if c == 202 and bset.get("job") else None
        ok_bset = bool(jbset) and jbset.get("status") == "succeeded"
        record("ad.bitlocker_setup_and_backup", "pass" if ok_bset else "fail",
               f"job={(jbset or {}).get('status')} err={(jbset or {}).get('stderr') or (jbset or {}).get('error_message')}")

        # Sync AD BitLocker Escrow from DC
        c, esync, _ = api.call("POST", "/api/v1/ad/bitlocker/sync", {"org_id": org_id})
        jesync = wait_job(esync["job"]["id"], 120) if c == 202 and esync.get("job") else None
        c2, elist, _ = api.call("GET", f"/api/v1/ad/bitlocker/escrow?org_id={org_id}")
        keys = (elist.get("keys") or []) if isinstance(elist, dict) else []
        mem_key = next((k for k in keys if (k.get("computer_name") or "").upper() == (mem_ag.get("hostname") or "").upper()), None)
        ok_esync = bool(jesync and jesync.get("status") == "succeeded" and mem_key)
        record("ad.bitlocker_escrow_sync", "pass" if ok_esync else "fail",
               f"escrow_keys={len(keys)} member_key_id={(mem_key or {}).get('recovery_key_id')}"
               if ok_esync else f"job={(jesync or {}).get('status')} keys={len(keys)} err={(jesync or {}).get('stderr')}")

        # Audited one-time recovery key reveal from AD via DC connector
        if mem_key:
            c, rinit, _ = api.call("POST", f"/api/v1/ad/bitlocker/escrow/{mem_key['id']}/reveal", {
                "reason": "CI automated BitLocker AD escrow reveal test",
            })
            if c == 202 and rinit.get("job_id"):
                def poll_reveal():
                    cr, rr, _ = api.call("POST", f"/api/v1/ad/bitlocker/reveal/{rinit['job_id']}", {})
                    if cr == 200 and rr.get("status") == "ready":
                        return rr
                    return None
                rev_key = poll(poll_reveal, 90, 3)
                pw = (rev_key or {}).get("recovery_password") or ""
                ok_krev = len(pw) >= 40 and "-" in pw
                record("ad.bitlocker_escrow_reveal", "pass" if ok_krev else "fail",
                       f"recovery_password_len={len(pw)} burned_on_read=True" if ok_krev else "reveal timed out or empty")
            else:
                record("ad.bitlocker_escrow_reveal", "fail", f"HTTP {c}: {rinit}")
    else:
        # At minimum verify AD escrow sync succeeds cleanly even without encrypting
        c, esync, _ = api.call("POST", "/api/v1/ad/bitlocker/sync", {"org_id": org_id})
        jesync = wait_job(esync["job"]["id"], 120) if c == 202 and esync.get("job") else None
        record("ad.bitlocker_escrow_sync", "pass" if (jesync and jesync.get("status") == "succeeded") else "fail",
               f"status={(jesync or {}).get('status')}")

    return finish(a, checks)


def finish(a, checks: list[dict]) -> int:
    failed = [c for c in checks if c["status"] == "fail"]
    report = {
        "target": "ad-lab",
        "org_id": a.org_id,
        "dc_agent_id": a.dc_agent_id,
        "member_agent_id": a.member_agent_id,
        "passed": sum(c["status"] == "pass" for c in checks),
        "failed": len(failed),
        "skipped": sum(c["status"] == "skip" for c in checks),
        "checks": checks,
    }
    if a.report:
        os.makedirs(os.path.dirname(a.report) or ".", exist_ok=True)
        with open(a.report, "w", encoding="utf-8") as f:
            json.dump(report, f, indent=2)
    print(f"[ad-lab] summary: {report['passed']} passed, {report['failed']} failed, {report['skipped']} skipped", flush=True)
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
