#!/usr/bin/env python3
"""Control-plane module smoke tests against a live isolated RMM server (stdlib only).

Exercises every server module that is not strictly tied to a single Windows agent:
  - Health & CA certificate download
  - UI locale prefs & branding (colors + SVG/PNG icon upload/get/delete)
  - Multi-tenant CRUD (organizations, computer groups, org groups, enrollment tokens)
  - Saved scripts library (server-side Ed25519 signing)
  - YAML Template Studio (list built-ins, preview, CRUD custom, built-in delete guard)
  - Software packages & overview endpoints (inventory, windows-updates, local-users, bitlocker, approvals)
  - ADMX presets, built-ins, Security Baseline compiler & custom ADMX/ADML XML CRUD
  - Registry .reg import, preview & saved policy CRUD
  - Monitoring rules CRUD & alerts listing
  - Auth settings, OIDC providers listing, User Management CRUD & RBAC 403 enforcement
  - ISO/IEC 27001:2022 audit log exports (CSV, PDF, XLSX, ODS, user_id scoping & self-audit)
  - Built-in agent release metadata (version match + binary download headers)
  - RustDesk API subset (login-options, config, installer, audit webhooks, read-only address book)

Check statuses: pass | fail | skip. Exits non-zero if any check fails.
"""
from __future__ import annotations

import argparse
import base64
import io
import json
import os
import secrets
import sys
import urllib.error
import urllib.request
import zipfile

# Minimal valid 1x1 transparent PNG
MINIMAL_PNG = base64.b64decode(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
)

CUSTOM_ADMX = """<?xml version="1.0" encoding="utf-8"?>
<policyDefinitions revision="1.0" schemaVersion="1.0">
  <policyNamespaces><target prefix="cismoke" namespace="CISmoke.Policies" /></policyNamespaces>
  <categories><category name="cismoke_cat" displayName="$(string.Cat_CISmoke)" /></categories>
  <policies>
    <policy name="SmokeFlag" class="Both" displayName="$(string.SmokeFlag)" key="Software\\Policies\\CISmoke" valueName="SmokeFlag">
      <parentCategory ref="cismoke_cat" />
      <enabledValue><decimal value="1"/></enabledValue>
      <disabledValue><decimal value="0"/></disabledValue>
    </policy>
  </policies>
</policyDefinitions>"""

CUSTOM_ADML = """<?xml version="1.0" encoding="utf-8"?>
<policyDefinitionResources revision="1.0" schemaVersion="1.0">
  <displayName>CI Smoke ADMX</displayName>
  <resources>
    <stringTable>
      <string id="Cat_CISmoke">CI Smoke Category</string>
      <string id="SmokeFlag">Enable CI Smoke Flag</string>
    </stringTable>
  </resources>
</policyDefinitionResources>"""


class Api:
    def __init__(self, base: str, token: str = ""):
        self.base = base.rstrip("/")
        self.token = token

    def _headers(self, token_override: str | None = None, content_type: str | None = "application/json") -> dict[str, str]:
        hdrs: dict[str, str] = {}
        if content_type:
            hdrs["Content-Type"] = content_type
        tok = self.token if token_override is None else token_override
        if tok:
            hdrs["Authorization"] = "Bearer " + tok
            hdrs["Cookie"] = "rmm_session=" + tok
        return hdrs

    def call_raw(
        self,
        method: str,
        path: str,
        data: bytes | None = None,
        *,
        token: str | None = None,
        content_type: str | None = "application/json",
        timeout: int = 30,
        read_limit: int | None = None,
    ) -> tuple[int, bytes, dict[str, str]]:
        req = urllib.request.Request(self.base + path, data=data, method=method, headers=self._headers(token, content_type))
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                raw = r.read() if read_limit is None else r.read(read_limit)
                return r.status, raw, {k.lower(): v for k, v in r.headers.items()}
        except urllib.error.HTTPError as e:
            raw = e.read() if read_limit is None else e.read(read_limit)
            return e.code, raw, {k.lower(): v for k, v in e.headers.items()}

    def call(
        self,
        method: str,
        path: str,
        body: dict | list | None = None,
        *,
        token: str | None = None,
        timeout: int = 30,
    ) -> tuple[int, object]:
        data = None if body is None else json.dumps(body).encode("utf-8")
        code, raw, _ = self.call_raw(method, path, data, token=token, timeout=timeout)
        if not raw:
            return code, {}
        try:
            return code, json.loads(raw)
        except Exception:
            return code, {"error": raw.decode("utf-8", errors="replace")}

    def upload_file(self, path: str, field: str, filename: str, content: bytes, mime: str) -> tuple[int, object]:
        boundary = "----rmmci-" + secrets.token_hex(8)
        parts = [
            f"--{boundary}\r\n".encode("utf-8"),
            f'Content-Disposition: form-data; name="{field}"; filename="{filename}"\r\n'.encode("utf-8"),
            f"Content-Type: {mime}\r\n\r\n".encode("utf-8"),
            content,
            f"\r\n--{boundary}--\r\n".encode("utf-8"),
        ]
        payload = b"".join(parts)
        code, raw, _ = self.call_raw(
            "POST",
            path,
            payload,
            content_type=f"multipart/form-data; boundary={boundary}",
        )
        try:
            return code, json.loads(raw) if raw else {}
        except Exception:
            return code, {"error": raw.decode("utf-8", errors="replace")}

    def login(self, email: str, password: str) -> tuple[int, str]:
        req = urllib.request.Request(
            self.base + "/api/v1/auth/login",
            data=json.dumps({"email": email, "password": password}).encode("utf-8"),
            method="POST",
            headers={"Content-Type": "application/json"},
        )
        try:
            with urllib.request.urlopen(req, timeout=15) as r:
                tok = ""
                for sc in r.headers.get_all("Set-Cookie") or []:
                    if sc.startswith("rmm_session="):
                        tok = sc.split("rmm_session=", 1)[1].split(";", 1)[0]
                        break
                return r.status, tok
        except urllib.error.HTTPError as e:
            return e.code, ""


def main() -> int:
    ap = argparse.ArgumentParser(description="Control-plane module smoke tests")
    ap.add_argument("--api", required=True)
    ap.add_argument("--token", default="")
    ap.add_argument("--expected-agent-version", default="0.6.0")
    ap.add_argument("--report", default="")
    a = ap.parse_args()

    api = Api(a.api, a.token)
    checks: list[dict[str, str]] = []
    suffix = secrets.token_hex(4)

    def record(name: str, status: str, detail: object = "") -> None:
        sdetail = str(detail)[:500]
        checks.append({"name": name, "status": status, "detail": sdetail})
        print(f"[modules] {status.upper():5} {name} {('- ' + sdetail[:200]) if sdetail else ''}")

    # 1. Core health & CA certificate
    c_h, h = api.call("GET", "/api/v1/health")
    c_ca, ca_raw, _ = api.call_raw("GET", "/api/v1/ca.pem", content_type=None)
    ok_core = (
        c_h == 200
        and isinstance(h, dict)
        and h.get("status") == "ok"
        and bool(h.get("script_sign_pub_key"))
        and c_ca == 200
        and b"BEGIN CERTIFICATE" in ca_raw
    )
    record("core.health_and_ca", "pass" if ok_core else "fail", f"health={c_h} ca={c_ca} len={len(ca_raw)}")

    # 2. UI locale preferences round-trip
    c_p0, p0 = api.call("GET", "/api/v1/ui/prefs")
    orig_locale = (p0.get("locale") if isinstance(p0, dict) else None) or "en"
    c_p1, p1 = api.call("POST", "/api/v1/ui/prefs", {"locale": "es"})
    c_p2, _ = api.call("POST", "/api/v1/ui/prefs", {"locale": orig_locale})
    ok_prefs = c_p0 == 200 and c_p1 == 200 and isinstance(p1, dict) and p1.get("locale") == "es" and c_p2 == 200
    record("ui.prefs_roundtrip", "pass" if ok_prefs else "fail", f"orig={orig_locale} set_es={c_p1} restore={c_p2}")

    # 3. UI branding colors & icon upload/get/delete
    c_b0, b0 = api.call("GET", "/api/v1/ui/branding")
    ok_brand = False
    brand_detail = f"get={c_b0}"
    try:
        c_b1, b1 = api.call("POST", "/api/v1/ui/branding", {
            "light_primary": "#123456",
            "light_secondary": "#654321",
            "dark_primary": "#0f62fe",
            "dark_secondary": "#393939",
        })
        c_up, up = api.upload_file("/api/v1/ui/branding/icon", "file", "ci.png", MINIMAL_PNG, "image/png")
        c_ico, ico_raw, _ = api.call_raw("GET", "/api/v1/ui/branding/icon", content_type=None)
        c_del, _ = api.call("DELETE", "/api/v1/ui/branding/icon")
        ok_brand = (
            c_b0 == 200
            and c_b1 == 200
            and isinstance(b1, dict)
            and b1.get("light_primary", "").lower() == "#123456"
            and c_up == 200
            and isinstance(up, dict)
            and up.get("has_icon") is True
            and c_ico == 200
            and ico_raw.startswith(b"\x89PNG")
            and c_del == 200
        )
        brand_detail = f"set={c_b1} upload={c_up} get_icon={c_ico}({len(ico_raw)}B) del={c_del}"
    finally:
        api.call("POST", "/api/v1/ui/branding", {"reset": True})
    record("ui.branding_roundtrip", "pass" if ok_brand else "fail", brand_detail)

    # 4. Tenancy CRUD: organizations, computer groups, org groups, enrollment tokens
    org_id = grp_id = ogrp_id = tok_id = ""
    try:
        c_o, o = api.call("POST", "/api/v1/organizations", {
            "name": f"CI Org {suffix}",
            "slug": f"ci-org-{suffix}",
            "description": "Ephemeral CI org",
            "contact_email": "ci@example.local",
        })
        org_id = (o.get("id") if isinstance(o, dict) else "") or ""
        c_og, oget = api.call("GET", f"/api/v1/organizations/{org_id}") if org_id else (0, {})
        c_ou, _ = api.call("PUT", f"/api/v1/organizations/{org_id}", {
            "name": f"CI Org Updated {suffix}",
            "description": "Updated",
            "contact_email": "ci2@example.local",
        }) if org_id else (0, {})

        c_g, g = api.call("POST", "/api/v1/groups", {
            "name": f"CI Group {suffix}",
            "slug": f"ci-grp-{suffix}",
            "description": "Ephemeral CI group",
            "color": "#0f62fe",
        })
        grp_id = (g.get("id") if isinstance(g, dict) else "") or ""
        c_gu, _ = api.call("PUT", f"/api/v1/groups/{grp_id}", {
            "name": f"CI Group Upd {suffix}",
            "description": "Updated",
            "color": "#198038",
        }) if grp_id else (0, {})

        c_ogc, og = api.call("POST", "/api/v1/org-groups", {
            "org_id": org_id,
            "name": f"CI OrgGroup {suffix}",
            "slug": f"ci-ogrp-{suffix}",
            "description": "Ephemeral org group",
            "color": "#8a3ffc",
        }) if org_id else (0, {})
        ogrp_id = (og.get("id") if isinstance(og, dict) else "") or ""
        c_ogu, _ = api.call("PUT", f"/api/v1/org-groups/{ogrp_id}", {
            "name": f"CI OrgGroup Upd {suffix}",
            "description": "Updated",
            "color": "#005d5d",
        }) if ogrp_id else (0, {})

        c_t, t = api.call("POST", "/api/v1/tokens", {"label": f"ci-smoke-{suffix}", "max_uses": 1})
        tok_id = (t.get("id") if isinstance(t, dict) else "") or ""
        c_tl, tlist = api.call("GET", "/api/v1/tokens")
        tok_found = isinstance(tlist, list) and any(isinstance(x, dict) and x.get("id") == tok_id for x in tlist)
        c_td, _ = api.call("DELETE", f"/api/v1/tokens/{tok_id}") if tok_id else (0, {})
        if c_td == 200:
            tok_id = ""

        c_ogd, _ = api.call("DELETE", f"/api/v1/org-groups/{ogrp_id}") if ogrp_id else (0, {})
        if c_ogd == 200:
            ogrp_id = ""
        c_gd, _ = api.call("DELETE", f"/api/v1/groups/{grp_id}") if grp_id else (0, {})
        if c_gd == 200:
            grp_id = ""
        c_od, _ = api.call("DELETE", f"/api/v1/organizations/{org_id}") if org_id else (0, {})
        if c_od == 200:
            org_id = ""

        ok_ten = (
            c_o in (200, 201) and c_og == 200 and isinstance(oget, dict) and c_ou == 200
            and c_g in (200, 201) and c_gu == 200
            and c_ogc in (200, 201) and c_ogu == 200
            and c_t in (200, 201) and c_tl == 200 and tok_found and c_td == 200
            and c_ogd == 200 and c_gd == 200 and c_od == 200
        )
        record(
            "tenancy.orgs_groups_tokens",
            "pass" if ok_ten else "fail",
            f"org={c_o}/{c_og}/{c_ou}/{c_od} grp={c_g}/{c_gu}/{c_gd} ogrp={c_ogc}/{c_ogu}/{c_ogd} tok={c_t}/{tok_found}/{c_td}",
        )
    finally:
        if tok_id:
            api.call("DELETE", f"/api/v1/tokens/{tok_id}")
        if ogrp_id:
            api.call("DELETE", f"/api/v1/org-groups/{ogrp_id}")
        if grp_id:
            api.call("DELETE", f"/api/v1/groups/{grp_id}")
        if org_id:
            api.call("DELETE", f"/api/v1/organizations/{org_id}")

    # 5. Saved scripts library
    c_sc, sc = api.call("POST", "/api/v1/scripts", {
        "name": f"CI Smoke Script {suffix}",
        "shell": "powershell",
        "run_as": "system",
        "body": "Write-Output 'CI_LIB_OK'",
        "timeout_seconds": 60,
    })
    sc_id = (sc.get("id") if isinstance(sc, dict) else "") or ""
    sc_sig = (sc.get("signature_hex") if isinstance(sc, dict) else "") or ""
    c_scl, scl = api.call("GET", "/api/v1/scripts")
    sc_found = isinstance(scl, list) and any(isinstance(x, dict) and x.get("id") == sc_id for x in scl)
    ok_sc = c_sc in (200, 201) and len(sc_sig) >= 64 and c_scl == 200 and sc_found
    record("scripts.library", "pass" if ok_sc else "fail", f"create={c_sc} sig_len={len(sc_sig)} found={sc_found}")

    # 6. YAML Template Studio CRUD + built-in protection
    tmpl_slug = f"ci-smoke-app-{suffix}"
    tmpl_yaml = (
        f"slug: {tmpl_slug}\n"
        "extends: msi\n"
        "name: CI Smoke App\n"
        'version: "1.0.0"\n'
        "category: Utilities\n"
        "description: Ephemeral CI validation template.\n"
        "download_url: https://example.com/ci-smoke-1.0.0.msi\n"
        "filename: ci-smoke-1.0.0.msi\n"
        "timeout_seconds: 120\n"
        "detection_rule:\n"
        "  type: registry_uninstall\n"
        "  display_name_contains: CI Smoke App\n"
        "parameters: []\n"
    )
    tmpl_created = False
    try:
        c_tl, tlist = api.call("GET", "/api/v1/templates")
        slugs = {x.get("slug") for x in (tlist if isinstance(tlist, list) else []) if isinstance(x, dict)}
        c_tp, tp = api.call("POST", "/api/v1/templates/preview", {"yaml": tmpl_yaml})
        c_ts, _ = api.call("POST", "/api/v1/templates", {"yaml": tmpl_yaml})
        tmpl_created = c_ts in (200, 201)
        c_tg, tg = api.call("GET", f"/api/v1/templates/{tmpl_slug}")
        c_tu, _ = api.call("PUT", f"/api/v1/templates/{tmpl_slug}", {"yaml": tmpl_yaml.replace("1.0.0", "1.0.1")})
        c_tguard, _ = api.call("DELETE", "/api/v1/templates/7zip")
        c_tdel, _ = api.call("DELETE", f"/api/v1/templates/{tmpl_slug}")
        if c_tdel == 200:
            tmpl_created = False
        ok_tmpl = (
            c_tl == 200 and {"7zip", "notepadplusplus"}.issubset(slugs)
            and c_tp == 200 and isinstance(tp, dict) and tp.get("slug") == tmpl_slug
            and c_ts in (200, 201) and c_tg == 200 and isinstance(tg, dict)
            and c_tu == 200 and c_tguard == 403 and c_tdel == 200
        )
        record(
            "templates.studio_crud",
            "pass" if ok_tmpl else "fail",
            f"list={c_tl}({len(slugs)}) prev={c_tp} save={c_ts} get={c_tg} upd={c_tu} guard={c_tguard} del={c_tdel}",
        )
    finally:
        if tmpl_created:
            api.call("DELETE", f"/api/v1/templates/{tmpl_slug}")

    # 7. ADMX presets, built-in templates, Security Baselines compiler & custom ADMX CRUD
    admx_slug = f"ci-smoke-admx-{suffix}"
    admx_created = False
    try:
        c_ap, ap_list = api.call("GET", "/api/v1/admx/presets")
        c_at, at_list = api.call("GET", "/api/v1/admx/templates")
        c_bc, bc = api.call("GET", "/api/v1/baselines/catalog")
        c_bcp, bcp = api.call("POST", "/api/v1/baselines/compile", {
            "role_id": "workstation",
            "enabled_pillars": ["credentials", "network_smb"],
            "exceptions": {"allow_rdp": True},
        })
        c_as, _ = api.call("POST", "/api/v1/admx/templates", {
            "slug": admx_slug,
            "name": "CI Smoke ADMX",
            "vendor": "CI",
            "admx_xml": CUSTOM_ADMX,
            "adml_xml": CUSTOM_ADML,
        })
        admx_created = c_as in (200, 201)
        c_ag, _ = api.call("GET", f"/api/v1/admx/templates/{admx_slug}")
        c_ad, _ = api.call("DELETE", f"/api/v1/admx/templates/{admx_slug}")
        if c_ad == 200:
            admx_created = False
        ok_admx = (
            c_ap == 200 and isinstance(ap_list, list) and len(ap_list) >= 3
            and c_at == 200 and isinstance(at_list, list) and len(at_list) >= 5
            and c_bc == 200 and isinstance(bc, dict) and len(bc.get("roles") or []) >= 3
            and c_bcp == 200 and isinstance(bcp, dict) and (bcp.get("operation_count") or 0) > 0
            and "Windows Registry Editor" in (bcp.get("reg_file") or "")
            and c_as in (200, 201) and c_ag == 200 and c_ad == 200
        )
        record(
            "admx.presets_and_baselines",
            "pass" if ok_admx else "fail",
            f"presets={c_ap}({len(ap_list) if isinstance(ap_list, list) else 0}) tmpls={c_at} compile={c_bcp}(ops={(bcp or {}).get('operation_count') if isinstance(bcp, dict) else 0}) custom={c_as}/{c_ag}/{c_ad}",
        )
    finally:
        if admx_created:
            api.call("DELETE", f"/api/v1/admx/templates/{admx_slug}")

    # 8. Registry .reg import, preview & saved policy CRUD
    pol_id = ""
    try:
        reg_sample = (
            "Windows Registry Editor Version 5.00\r\n\r\n"
            "[HKEY_LOCAL_MACHINE\\SOFTWARE\\RMM-CI-Import]\r\n"
            '"Enabled"=dword:00000001\r\n'
        )
        c_ri, ri = api.call("POST", "/api/v1/registry/import-reg", {"content": reg_sample})
        ops = (ri.get("operations") if isinstance(ri, dict) else None) or []
        c_rp, rp = api.call("POST", "/api/v1/registry/preview", {"custom_ops": ops})
        c_rs, rs = api.call("POST", "/api/v1/registry/policies", {
            "module": "registry",
            "name": f"CI Smoke Policy {suffix}",
            "description": "Ephemeral policy CRUD test",
            "custom_ops": ops,
        })
        pol_obj = (rs.get("policy") if isinstance(rs, dict) else None) or {}
        pol_id = pol_obj.get("id") or ""
        c_rg, _ = api.call("GET", f"/api/v1/registry/policies/{pol_id}") if pol_id else (0, {})
        c_rd, _ = api.call("DELETE", f"/api/v1/registry/policies/{pol_id}") if pol_id else (0, {})
        if c_rd == 200:
            pol_id = ""
        ok_reg = (
            c_ri == 200 and len(ops) == 1
            and c_rp == 200 and isinstance(rp, dict) and rp.get("count") == 1
            and c_rs in (200, 201) and c_rg == 200 and c_rd == 200
        )
        record("registry.policies_and_import", "pass" if ok_reg else "fail", f"import={c_ri}({len(ops)}) prev={c_rp} save={c_rs} get={c_rg} del={c_rd}")
    finally:
        if pol_id:
            api.call("DELETE", f"/api/v1/registry/policies/{pol_id}")

    # 9. Monitoring rules CRUD + alerts + overview endpoints
    rule_id = ""
    try:
        c_mc, mr = api.call("POST", "/api/v1/monitors/rules", {
            "name": f"CI High CPU {suffix}",
            "description": "Ephemeral monitor rule",
            "enabled": True,
            "metric_type": "cpu_pct",
            "operator": "gt",
            "threshold": 99,
            "severity": "warning",
            "cooldown_seconds": 300,
            "remediation_type": "none",
            "remediation_shell": "powershell",
        })
        rule_id = (mr.get("id") if isinstance(mr, dict) else "") or ""
        c_ml, mlist = api.call("GET", "/api/v1/monitors/rules")
        rule_found = isinstance(mlist, list) and any(isinstance(x, dict) and x.get("id") == rule_id for x in mlist)
        c_mu, _ = api.call("PUT", f"/api/v1/monitors/rules/{rule_id}", {
            "name": f"CI High CPU Upd {suffix}",
            "description": "Updated",
            "enabled": False,
            "metric_type": "cpu_pct",
            "operator": "gt",
            "threshold": 98,
            "severity": "critical",
            "cooldown_seconds": 600,
            "remediation_type": "none",
            "remediation_shell": "powershell",
        }) if rule_id else (0, {})
        c_md, _ = api.call("DELETE", f"/api/v1/monitors/rules/{rule_id}") if rule_id else (0, {})
        if c_md == 200:
            rule_id = ""
        c_ma, alerts = api.call("GET", "/api/v1/monitors/alerts")
        ov_paths = [
            "/api/v1/packages",
            "/api/v1/inventory/overview",
            "/api/v1/windows-updates/overview",
            "/api/v1/local-users/overview",
            "/api/v1/bitlocker/overview",
            "/api/v1/approvals",
            "/api/v1/auth/status",
            "/api/v1/auth/providers",
            "/api/v1/auth/settings",
        ]
        ov_codes = {p: api.call("GET", p)[0] for p in ov_paths}
        ok_mon = (
            c_mc in (200, 201) and c_ml == 200 and rule_found and c_mu == 200 and c_md == 200
            and c_ma == 200 and isinstance(alerts, list)
            and all(code == 200 for code in ov_codes.values())
        )
        record(
            "monitoring.rules_and_overviews",
            "pass" if ok_mon else "fail",
            f"rule={c_mc}/{rule_found}/{c_mu}/{c_md} alerts={c_ma} bad_ov={[k for k, v in ov_codes.items() if v != 200]}",
        )
    finally:
        if rule_id:
            api.call("DELETE", f"/api/v1/monitors/rules/{rule_id}")

    # 10. User Management, RBAC enforcement & ISO/IEC 27001:2022 audit exports (CSV/PDF/XLSX/ODS)
    viewer_id = operator_id = ""
    try:
        viewer_pw = secrets.token_urlsafe(16)
        operator_pw = secrets.token_urlsafe(16)
        viewer_email = f"ci-viewer-{suffix}@rmm.local"
        operator_email = f"ci-operator-{suffix}@rmm.local"

        c_cv, uv = api.call("POST", "/api/v1/auth/users", {
            "email": viewer_email,
            "display_name": "CI Viewer",
            "role": "viewer",
            "password": viewer_pw,
        })
        viewer_id = (uv.get("id") if isinstance(uv, dict) else "") or ""
        c_co, uo = api.call("POST", "/api/v1/auth/users", {
            "email": operator_email,
            "display_name": "CI Operator",
            "role": "operator",
            "password": operator_pw,
        })
        operator_id = (uo.get("id") if isinstance(uo, dict) else "") or ""

        c_lv, vtok = api.login(viewer_email, viewer_pw)
        c_lo, otok = api.login(operator_email, operator_pw)

        c_v_read, _ = api.call("GET", "/api/v1/agents", token=vtok)
        c_v_org, _ = api.call("POST", "/api/v1/organizations", {"name": "Forbidden", "slug": f"fb-{suffix}"}, token=vtok)
        c_v_exp, _, _ = api.call_raw("GET", "/api/v1/audit-logs/export?format=csv", token=vtok, content_type=None)
        c_o_read, _ = api.call("GET", "/api/v1/agents", token=otok)
        c_o_usr, _ = api.call("POST", "/api/v1/auth/users", {"email": f"x-{suffix}@rmm.local", "role": "viewer", "password": viewer_pw}, token=otok)
        c_o_exp, _, _ = api.call_raw("GET", "/api/v1/audit-logs/export?format=csv", token=otok, content_type=None)

        ok_rbac = (
            c_cv in (200, 201) and c_co in (200, 201)
            and c_lv == 200 and bool(vtok) and c_lo == 200 and bool(otok)
            and c_v_read == 200 and c_v_org == 403 and c_v_exp == 403
            and c_o_read == 200 and c_o_usr == 403 and c_o_exp == 403
        )
        record(
            "auth.rbac_and_users",
            "pass" if ok_rbac else "fail",
            f"v={c_lv}(read={c_v_read},org={c_v_org},exp={c_v_exp}) o={c_lo}(read={c_o_read},usr={c_o_usr},exp={c_o_exp})",
        )

        # ISO 27001 exports (CSV, PDF, XLSX, ODS + user_id scoped)
        c_csv, csv_b, csv_h = api.call_raw("GET", "/api/v1/audit-logs/export?format=csv&lang=en", content_type=None)
        csv_ok = (
            c_csv == 200
            and "text/csv" in csv_h.get("content-type", "")
            and b"impact" in csv_b
            and b"iso_control" in csv_b
            and b"ISO/IEC 27001:2022" in csv_b
        )

        c_pdf, pdf_b, _ = api.call_raw("GET", "/api/v1/audit-logs/export?format=pdf&lang=es", content_type=None)
        pdf_ok = c_pdf == 200 and pdf_b.startswith(b"%PDF-") and b"%%EOF" in pdf_b[-64:]

        c_xlsx, xlsx_b, _ = api.call_raw("GET", "/api/v1/audit-logs/export?format=xlsx&lang=en", content_type=None)
        xlsx_ok = False
        if c_xlsx == 200:
            try:
                with zipfile.ZipFile(io.BytesIO(xlsx_b)) as zf:
                    names = set(zf.namelist())
                    wb_ok = "[Content_Types].xml" in names and "xl/workbook.xml" in names
                    s1 = zf.read("xl/worksheets/sheet1.xml") if "xl/worksheets/sheet1.xml" in names else b""
                    xlsx_ok = wb_ok and b"mergeCells" in s1
            except zipfile.BadZipFile:
                xlsx_ok = False

        c_ods, ods_b, _ = api.call_raw("GET", "/api/v1/audit-logs/export?format=ods&lang=es", content_type=None)
        ods_ok = False
        if c_ods == 200:
            try:
                with zipfile.ZipFile(io.BytesIO(ods_b)) as zf:
                    infos = zf.infolist()
                    first = infos[0] if infos else None
                    content = zf.read("content.xml") if "content.xml" in zf.namelist() else b""
                    ods_ok = (
                        first is not None
                        and first.filename == "mimetype"
                        and first.compress_type == zipfile.ZIP_STORED
                        and (first.flag_bits & 0x8) == 0
                        and b"table:number-columns-spanned" in content
                    )
            except zipfile.BadZipFile:
                ods_ok = False

        c_usr_exp, usr_csv_b, _ = api.call_raw(
            "GET", f"/api/v1/audit-logs/export?format=csv&user_id={viewer_id}", content_type=None
        ) if viewer_id else (0, b"", {})
        usr_exp_ok = c_usr_exp == 200 and viewer_email.encode("utf-8") in usr_csv_b

        c_al, al_rows = api.call("GET", "/api/v1/audit-logs?action=audit.report.export")
        self_audit_ok = c_al == 200 and isinstance(al_rows, list) and len(al_rows) >= 4

        ok_audit = csv_ok and pdf_ok and xlsx_ok and ods_ok and usr_exp_ok and self_audit_ok
        record(
            "audit.iso27001_exports",
            "pass" if ok_audit else "fail",
            f"csv={csv_ok}({c_csv}) pdf={pdf_ok}({c_pdf}) xlsx={xlsx_ok}({c_xlsx}) ods={ods_ok}({c_ods}) user_scope={usr_exp_ok} self_audit={self_audit_ok}",
        )
    finally:
        if viewer_id:
            api.call("DELETE", f"/api/v1/auth/users/{viewer_id}")
        if operator_id:
            api.call("DELETE", f"/api/v1/auth/users/{operator_id}")

    # 11. Built-in agent releases & binary downloads
    c_rel, rel = api.call("GET", "/api/v1/agent-releases/builtin")
    srv_ver = (rel.get("server_version") if isinstance(rel, dict) else "") or ""
    c_win, win_head, _ = api.call_raw("GET", "/api/v1/agent-binary/windows/amd64", content_type=None, read_limit=64)
    c_lin, lin_head, _ = api.call_raw("GET", "/api/v1/agent-binary/linux/amd64", content_type=None, read_limit=64)
    win_mz = win_head[:2] == b"MZ"
    lin_elf = lin_head[:4] == b"\x7fELF"
    ok_rel = (
        c_rel == 200
        and isinstance(rel, dict)
        and srv_ver == a.expected_agent_version
        and rel.get("available") is True
        and c_win == 200 and win_mz
        and c_lin == 200 and lin_elf
    )
    record(
        "agentbin.builtin_and_downloads",
        "pass" if ok_rel else "fail",
        f"ver={srv_ver}(want {a.expected_agent_version}) win={c_win}(MZ={win_mz}) lin={c_lin}(ELF={lin_elf})",
    )

    # 12. RustDesk API subset (config, webhooks, read-only address book)
    c_lo, _ = api.call("GET", "/api/login-options")
    c_rc, rc = api.call("GET", "/api/v1/rustdesk/config")
    c_ac, _ = api.call("POST", "/api/audit/conn", {"id": "999000111", "action": "new", "ip": "127.0.0.1"})
    c_af, _ = api.call("POST", "/api/audit/file", {"id": "999000111", "ip": "127.0.0.1", "path": "C:\\Temp\\ci.txt", "type": 1})
    c_abp, _ = api.call("GET", "/api/ab/peers")
    c_abper, _ = api.call("GET", "/api/ab/personal")
    c_abro, _ = api.call("POST", "/api/ab/peer/add/ci-test", {})
    c_ri, _, _ = api.call_raw("GET", "/api/v1/rustdesk/installer/windows/amd64", content_type=None, read_limit=16)
    inst_avail = bool(rc.get("installer_available")) if isinstance(rc, dict) else False
    inst_ok = (c_ri == 200) if inst_avail else True
    ok_rd = (
        c_lo == 200
        and c_rc == 200 and isinstance(rc, dict) and bool(rc.get("enabled")) and bool(rc.get("key"))
        and c_ac == 200 and c_af == 200
        and c_abp == 200 and c_abper == 200 and c_abro == 403
        and inst_ok
    )
    record(
        "rustdesk.api_subset",
        "pass" if ok_rd else "fail",
        f"login_opt={c_lo} cfg={c_rc} audit={c_ac}/{c_af} ab={c_abp}/{c_abper}/ro={c_abro} inst={c_ri}(avail={inst_avail})",
    )

    failed = [c for c in checks if c["status"] == "fail"]
    report = {
        "target": "Control Plane Modules",
        "passed": sum(c["status"] == "pass" for c in checks),
        "failed": len(failed),
        "skipped": sum(c["status"] == "skip" for c in checks),
        "checks": checks,
    }
    if a.report:
        os.makedirs(os.path.dirname(a.report) or ".", exist_ok=True)
        with open(a.report, "w", encoding="utf-8") as f:
            json.dump(report, f, indent=2)
    print(f"[modules] summary: {report['passed']} passed, {report['failed']} failed, {report['skipped']} skipped")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
