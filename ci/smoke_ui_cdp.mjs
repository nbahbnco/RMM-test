#!/usr/bin/env node
/**
 * Headless Chrome DevTools Protocol (CDP) WebGUI E2E test suite (zero npm dependencies).
 *
 * Drives /usr/bin/chromium directly over CDP WebSocket (Node 22+/26 native WebSocket):
 *  - Verifies Carbon v11 UIShell renders with ZERO legacy <iframe> fallbacks
 *  - Clicks through all 17 native SideNav views and asserts headings + core DOM
 *  - Exercises interactive flows (g10/g100 theme toggle, Live Output Drawer,
 *    YAML Template Studio validation, Security Baseline compile, Settings MSI + RustDesk relay)
 *  - Fails on any uncaught JS exception, console.error, or HTTP >= 500 / broken asset 404
 *  - Optionally saves PNG screenshots & writes a structured JSON report matching ci/smoke_*.py
 *
 * Usage:
 *   node ci/smoke_ui_cdp.mjs --url http://127.0.0.1:38090 \
 *     [--email ci-admin@rmm.local --password ...] [--token <rmm_session>] \
 *     [--expect-relay] [--expect-msi] \
 *     [--screenshots-dir ci/artifacts/ui-shots] [--report ci/artifacts/report-ui-cdp.json]
 */

import { spawn } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';

function parseArgs(argv) {
  const out = {
    url: 'http://127.0.0.1:8090',
    email: '',
    password: '',
    token: '',
    chrome: process.env.CHROME_BIN || '/usr/bin/chromium',
    screenshotsDir: '',
    report: '',
    expectRelay: false,
    expectMsi: false,
  };
  for (let i = 2; i < argv.length; i++) {
    const a = argv[i];
    if (a === '--url') out.url = argv[++i];
    else if (a === '--email') out.email = argv[++i];
    else if (a === '--password') out.password = argv[++i];
    else if (a === '--token') out.token = argv[++i];
    else if (a === '--chrome') out.chrome = argv[++i];
    else if (a === '--screenshots-dir') out.screenshotsDir = argv[++i];
    else if (a === '--report') out.report = argv[++i];
    else if (a === '--expect-relay') out.expectRelay = true;
    else if (a === '--expect-msi') out.expectMsi = true;
  }
  return out;
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function findFreePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      srv.close(() => resolve(addr.port));
    });
    srv.on('error', reject);
  });
}

async function waitForCDP(port, timeoutMs = 15000) {
  const end = Date.now() + timeoutMs;
  while (Date.now() < end) {
    try {
      const r = await fetch(`http://127.0.0.1:${port}/json/list`, { signal: AbortSignal.timeout(1500) });
      if (r.ok) {
        const list = await r.json();
        const page = list.find((t) => t.type === 'page' && t.webSocketDebuggerUrl);
        if (page) return page.webSocketDebuggerUrl;
      }
    } catch {
      // retry
    }
    await sleep(250);
  }
  throw new Error(`Chromium CDP on port ${port} did not become ready within ${timeoutMs}ms`);
}

class CDPClient {
  constructor(wsUrl) {
    this.wsUrl = wsUrl;
    this.ws = null;
    this.seq = 0;
    this.pending = new Map();
    this.listeners = new Map();
  }

  connect() {
    return new Promise((resolve, reject) => {
      this.ws = new WebSocket(this.wsUrl);
      this.ws.addEventListener('open', () => resolve());
      this.ws.addEventListener('error', (err) => reject(err));
      this.ws.addEventListener('message', (ev) => {
        const msg = JSON.parse(String(ev.data));
        if (msg.id && this.pending.has(msg.id)) {
          const { res, rej } = this.pending.get(msg.id);
          this.pending.delete(msg.id);
          if (msg.error) rej(new Error(msg.error.message || JSON.stringify(msg.error)));
          else res(msg.result);
        } else if (msg.method) {
          const cbs = this.listeners.get(msg.method) || [];
          for (const cb of cbs) cb(msg.params);
        }
      });
    });
  }

  on(event, cb) {
    if (!this.listeners.has(event)) this.listeners.set(event, []);
    this.listeners.get(event).push(cb);
  }

  send(method, params = {}) {
    const id = ++this.seq;
    return new Promise((res, rej) => {
      this.pending.set(id, { res, rej });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }

  async eval(expression) {
    const res = await this.send('Runtime.evaluate', {
      expression,
      awaitPromise: true,
      returnByValue: true,
    });
    if (res.exceptionDetails) {
      throw new Error(res.exceptionDetails.text || JSON.stringify(res.exceptionDetails));
    }
    return res.result?.value;
  }

  async waitFor(expression, timeoutMs = 10000, intervalMs = 150) {
    const end = Date.now() + timeoutMs;
    while (Date.now() < end) {
      const val = await this.eval(expression);
      if (val) return val;
      await sleep(intervalMs);
    }
    return null;
  }

  close() {
    try { this.ws?.close(); } catch { /* ignore */ }
  }
}

const VIEWS = [
  { id: 'endpoints', title: 'Endpoints & Fleet' },
  { id: 'orgs', title: 'Organizations & Groups' },
  { id: 'scripts', title: 'Remote Scripting' },
  { id: 'apps', title: 'Software & Deployments' },
  { id: 'studio', title: 'YAML Template Studio' },
  { id: 'admx', title: 'ADMX Policy Templates' },
  { id: 'registry', title: 'Registry Editor' },
  { id: 'baselines', title: 'Security Baselines' },
  { id: 'updates', title: 'Windows Updates' },
  { id: 'jitad', title: 'Active Directory & JIT' },
  { id: 'secad', title: 'Endpoint Security' },
  { id: 'live', title: 'Live Troubleshooting' },
  { id: 'monitor', title: 'Inventory & Monitoring' },
  { id: 'jobs', title: 'Jobs & Activity' },
  { id: 'users', title: 'User Management & Audit Reports' },
  { id: 'auth', title: 'OIDC, RBAC & Governance' },
  { id: 'settings', title: 'Console & Server Settings' },
  { id: 'docs', title: 'User Manual' },
];

async function main() {
  const args = parseArgs(process.argv);
  const baseUrl = args.url.replace(/\/+$/, '');
  const checks = [];

  const record = (name, status, detail = '') => {
    checks.push({ name, status, detail: String(detail).slice(0, 500) });
    console.log(`[ui-cdp] ${status.toUpperCase().padEnd(5)} ${name}${detail ? ' - ' + String(detail).slice(0, 200) : ''}`);
  };

  if (args.screenshotsDir) {
    fs.mkdirSync(args.screenshotsDir, { recursive: true });
  }

  const port = await findFreePort();
  const profileDir = fs.mkdtempSync(path.join(os.tmpdir(), 'rmm-cdp-profile-'));
  let chromeProc = null;
  let cdp = null;

  const uncaughtExceptions = [];
  const consoleErrors = [];
  const badHttpResponses = [];

  try {
    chromeProc = spawn(args.chrome, [
      '--headless=new',
      '--no-sandbox',
      '--disable-gpu',
      '--disable-dev-shm-usage',
      '--lang=en-US',
      '--window-size=1440,900',
      `--remote-debugging-port=${port}`,
      `--user-data-dir=${profileDir}`,
      'about:blank',
    ], {
      stdio: ['ignore', 'ignore', 'pipe'],
      env: { ...process.env, LANG: 'en_US.UTF-8', LC_ALL: 'en_US.UTF-8' },
    });

    const wsUrl = await waitForCDP(port, 20000);
    cdp = new CDPClient(wsUrl);
    await cdp.connect();

    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');
    await cdp.send('Network.enable');
    await cdp.send('Network.setExtraHTTPHeaders', {
      headers: { 'Accept-Language': 'en-US,en;q=0.9' },
    });
    await cdp.send('Emulation.setDeviceMetricsOverride', {
      width: 1920,
      height: 1080,
      deviceScaleFactor: 1,
      mobile: false,
    });

    cdp.on('Runtime.exceptionThrown', (p) => {
      const txt = p.exceptionDetails?.exception?.description || p.exceptionDetails?.text || 'Unknown JS exception';
      uncaughtExceptions.push(txt);
    });
    cdp.on('Runtime.consoleAPICalled', (p) => {
      if (p.type === 'error') {
        const msg = (p.args || []).map((a) => a.value ?? a.description ?? '').join(' ');
        consoleErrors.push(msg);
      }
    });
    cdp.on('Network.responseReceived', (p) => {
      const st = p.response?.status || 0;
      const url = p.response?.url || '';
      if (!url.startsWith(baseUrl)) return;
      // Ignore expected 404 on optional /api/v1/ad/directory when org has no AD configured yet
      if (st === 404 && url.includes('/api/v1/ad/directory')) return;
      if (st >= 500 || (st === 404 && (url.includes('/assets/') || url.includes('/api/v1/')))) {
        badHttpResponses.push(`HTTP ${st} ${url}`);
      }
    });

    // Inject session cookie if provided
    if (args.token) {
      const parsed = new URL(baseUrl);
      await cdp.send('Network.setCookie', {
        name: 'rmm_session',
        value: args.token,
        domain: parsed.hostname,
        path: '/',
        httpOnly: true,
        sameSite: 'Lax',
      });
    }

    // 1. Navigate to console root and wait for Carbon UIShell
    await cdp.send('Page.navigate', { url: `${baseUrl}/` });
    const shellReady = await cdp.waitFor(
      `Boolean(document.querySelector('header[aria-label="RMM Console"]') && document.querySelector('nav[aria-label="Side navigation"]'))`,
      12000,
    );
    record('ui.shell_load', shellReady ? 'pass' : 'fail', shellReady ? `loaded ${baseUrl}/` : 'Carbon UIShell did not render');
    if (!shellReady) {
      return finish(args, checks);
    }

    // Optional login flow if auth is enforced and no cookie was supplied
    if (!args.token && args.email && args.password) {
      const hasLogin = await cdp.eval(`Boolean(document.querySelector('#auth-email'))`);
      if (hasLogin) {
        await cdp.eval(`(() => {
          const setVal = (sel, val) => {
            const el = document.querySelector(sel);
            if (!el) return;
            const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
            setter.call(el, val);
            el.dispatchEvent(new Event('input', { bubbles: true }));
          };
          setVal('#auth-email', ${JSON.stringify(args.email)});
          setVal('#auth-password', ${JSON.stringify(args.password)});
        })()`);
        await sleep(150);
        await cdp.eval(`document.querySelector('button[type="submit"]')?.click()`);
        await sleep(800);
      }
    }

    // 2. Visit all 16 native Carbon v11 views via real SideNav link clicks
    for (const v of VIEWS) {
      const clicked = await cdp.eval(`(() => {
        const link = document.querySelector('a[href="#${v.id}"]');
        if (!link) return false;
        link.click();
        return true;
      })()`);
      if (!clicked) {
        record(`ui.view.${v.id}`, 'fail', `SideNav link a[href="#${v.id}"] not found`);
        continue;
      }

      const heading = await cdp.waitFor(
        `(() => {
          const h = document.querySelector('h1.rmm-page-title');
          return h && h.textContent.includes(${JSON.stringify(v.title)}) ? h.textContent.trim() : null;
        })()`,
        6000,
      );
      await sleep(300);
      const iframeCount = await cdp.eval(`document.querySelectorAll('iframe').length`);
      const ok = Boolean(heading) && iframeCount === 0;
      record(
        `ui.view.${v.id}`,
        ok ? 'pass' : 'fail',
        ok ? `"${heading}" (native, 0 iframes)` : `heading=${JSON.stringify(heading)} iframes=${iframeCount}`,
      );

      if (args.screenshotsDir && ok) {
        const shot = await cdp.send('Page.captureScreenshot', { format: 'png' });
        fs.writeFileSync(path.join(args.screenshotsDir, `${v.id}.png`), Buffer.from(shot.data, 'base64'));
      }
    }

    // 3. Interactive check: Carbon g10 <-> g100 theme switcher
    const themeBefore = await cdp.eval(`document.documentElement.dataset.carbonTheme`);
    await cdp.eval(`document.querySelector('button[aria-label*="Switch to Carbon"]')?.click()`);
    await sleep(250);
    const themeAfter = await cdp.eval(`document.documentElement.dataset.carbonTheme`);
    const themeOk = Boolean(themeBefore && themeAfter && themeBefore !== themeAfter);
    record('ui.interactive.theme_toggle', themeOk ? 'pass' : 'fail', `${themeBefore} -> ${themeAfter}`);
    // Toggle back so light mode stays default
    if (themeOk) {
      await cdp.eval(`document.querySelector('button[aria-label*="Switch to Carbon"]')?.click()`);
      await sleep(150);
    }

    // 4. Interactive check: Live Output Drawer open & close
    await cdp.eval(`document.querySelector('button[aria-label="Toggle Live Output Drawer"]')?.click()`);
    await sleep(200);
    const drawerVisible = await cdp.eval(`Boolean(document.querySelector('.rmm-drawer-body'))`);
    await cdp.eval(`document.querySelector('button[aria-label="Toggle Live Output Drawer"]')?.click()`);
    await sleep(150);
    record('ui.interactive.live_drawer', drawerVisible ? 'pass' : 'fail', drawerVisible ? 'drawer opened & closed cleanly' : '.rmm-drawer-body not rendered');

    // 4b. Interactive check: Remote Scripting requires at least 1 target and shows loose endpoints + multi-group pickers
    await cdp.eval(`document.querySelector('a[href="#scripts"]')?.click()`);
    await sleep(300);
    const scriptsCheck = await cdp.eval(`(() => {
      const hasAgents = Boolean(document.querySelector('#script-target-agents'));
      const hasOrgs = Boolean(document.querySelector('#script-target-orgs'));
      const hasGroups = Boolean(document.querySelector('#script-target-groups'));
      const hasOrgGroups = Boolean(document.querySelector('#script-target-org-groups'));
      const runBtn = Array.from(document.querySelectorAll('button')).find((b) => b.textContent.includes('Sign & Execute'));
      const disabledWhenEmpty = Boolean(runBtn && runBtn.disabled);
      return { hasAgents, hasOrgs, hasGroups, hasOrgGroups, disabledWhenEmpty };
    })()`);
    const scriptsOk =
      scriptsCheck?.hasAgents &&
      scriptsCheck?.hasOrgs &&
      scriptsCheck?.hasGroups &&
      scriptsCheck?.hasOrgGroups &&
      scriptsCheck?.disabledWhenEmpty;
    record(
      'ui.interactive.scripts_targeting',
      scriptsOk ? 'pass' : 'fail',
      JSON.stringify(scriptsCheck),
    );

    // 4c. Interactive check: User Management & ISO 27001 Audit Report exports (CSV + PDF)
    await cdp.eval(`document.querySelector('a[href="#users"]')?.click()`);
    await sleep(300);
    await cdp.eval(`(() => {
      const tab = Array.from(document.querySelectorAll('[role="tab"]')).find((t) => t.textContent.includes('ISO 27001'));
      if (tab) tab.click();
    })()`);
    await sleep(400);
    if (args.screenshotsDir) {
      const shot = await cdp.send('Page.captureScreenshot', { format: 'png' });
      fs.writeFileSync(path.join(args.screenshotsDir, 'users-audit-iso27001.png'), Buffer.from(shot.data, 'base64'));
    }
    const jsonExpandCheck = await cdp.eval(`(() => {
      const btn = document.querySelector('[data-testid="audit-detail-toggle"]');
      if (!btn) return { ok: false, reason: 'no toggle' };
      const before = btn.getAttribute('aria-expanded');
      btn.click();
      return { ok: true, before };
    })()`);
    await sleep(150);
    const jsonPrettyCheck = await cdp.eval(`(() => {
      const pre = document.querySelector('[data-testid="audit-detail-pretty"]');
      const txt = pre ? pre.textContent || '' : '';
      return { hasPretty: Boolean(pre), multiline: txt.includes('\\n  ') };
    })()`);
    if (args.screenshotsDir) {
      const shotExp = await cdp.send('Page.captureScreenshot', { format: 'png' });
      fs.writeFileSync(path.join(args.screenshotsDir, 'users-audit-expanded.png'), Buffer.from(shotExp.data, 'base64'));
    }
    const exportCheck = await cdp.eval(`(async () => {
      const csvRes = await fetch('/api/v1/audit-logs/export?format=csv&lang=es', { credentials: 'same-origin' });
      const csvText = await csvRes.text();
      const csvHeader = (csvText.split(/\\r?\\n/)[0] || '').replace(/^\\uFEFF/, '');
      const csvHash = csvRes.headers.get('X-Audit-Payload-SHA256') || '';
      const pdfRes = await fetch('/api/v1/audit-logs/export?format=pdf&lang=es', { credentials: 'same-origin' });
      const pdfBuf = new Uint8Array(await pdfRes.arrayBuffer());
      const pdfHead = String.fromCharCode(...pdfBuf.slice(0, 8));
      const pdfHash = pdfRes.headers.get('X-Audit-Payload-SHA256') || '';
      const xlsxRes = await fetch('/api/v1/audit-logs/export?format=xlsx&lang=es', { credentials: 'same-origin' });
      const xlsxBuf = new Uint8Array(await xlsxRes.arrayBuffer());
      const xlsxHash = xlsxRes.headers.get('X-Audit-Payload-SHA256') || '';
      const odsRes = await fetch('/api/v1/audit-logs/export?format=ods&lang=es', { credentials: 'same-origin' });
      const odsBuf = new Uint8Array(await odsRes.arrayBuffer());
      const odsHash = odsRes.headers.get('X-Audit-Payload-SHA256') || '';
      const hasBtns = Boolean(
        document.querySelector('#audit-export-csv') &&
        document.querySelector('#audit-export-ods') &&
        document.querySelector('#audit-export-xlsx') &&
        document.querySelector('#audit-export-pdf'),
      );
      const userSel = document.querySelector('#audit-user-select');
      const hasUserSelect = Boolean(userSel && userSel.options && userSel.options.length >= 2);
      const hasImpactCol = csvHeader.includes(',impact,') && !csvHeader.includes(',severity,');
      const noEmptyJson = !csvText.includes('""org_id""') && !csvText.includes('""""""');
      const isZip = (b) => b.length > 4 && b[0] === 0x50 && b[1] === 0x4b;
      return {
        hasBtns,
        hasUserSelect,
        hasImpactCol,
        noEmptyJson,
        jsonExpandOk: ${JSON.stringify(jsonExpandCheck)}.before === 'false' && ${JSON.stringify(jsonPrettyCheck)}.hasPretty && ${JSON.stringify(jsonPrettyCheck)}.multiline,
        csvStatus: csvRes.status,
        csvOk: csvRes.ok && csvHeader.includes('iso_control') && hasImpactCol && csvHash.length === 64,
        pdfStatus: pdfRes.status,
        pdfType: pdfRes.headers.get('Content-Type') || '',
        pdfBytes: pdfBuf.length,
        pdfOk: pdfRes.ok && pdfHead.startsWith('%PDF-1.4') && pdfHash.length === 64,
        xlsxOk: xlsxRes.ok && isZip(xlsxBuf) && xlsxHash.length === 64,
        odsOk: odsRes.ok && isZip(odsBuf) && odsHash.length === 64,
      };
    })()`);
    record(
      'ui.interactive.iso27001_audit_export',
      exportCheck?.hasBtns && exportCheck?.hasUserSelect && exportCheck?.csvOk && exportCheck?.pdfOk && exportCheck?.xlsxOk && exportCheck?.odsOk && exportCheck?.jsonExpandOk ? 'pass' : 'fail',
      JSON.stringify(exportCheck),
    );

    // 5. Interactive check: Security Baselines compiler preview
    await cdp.eval(`document.querySelector('a[href="#baselines"]')?.click()`);
    await sleep(400);
    await cdp.eval(`(() => {
      const btn = Array.from(document.querySelectorAll('button')).find((b) => b.textContent.includes('Compile & Preview'));
      btn?.click();
    })()`);
    const compiledPre = await cdp.waitFor(
      `(() => {
        const pre = document.querySelector('main pre.rmm-drawer-pre');
        return pre && pre.textContent.includes('Windows Registry Editor') ? pre.textContent.length : null;
      })()`,
      6000,
    );
    record(
      'ui.interactive.baseline_compile',
      compiledPre ? 'pass' : 'fail',
      compiledPre ? `compiled .reg preview rendered (${compiledPre} chars)` : 'no .reg preview rendered',
    );

    // 5b. Interactive check: YAML Template Studio syntax highlighting, live verifier & autocomplete
    await cdp.eval(`document.querySelector('a[href="#studio"]')?.click()`);
    await sleep(400);
    const yamlCheck = await cdp.eval(`(() => {
      const editor = document.querySelector('[data-testid="yaml-editor"]');
      const keys = editor ? editor.querySelectorAll('.rmm-yaml-key').length : 0;
      const newBtn = Array.from(document.querySelectorAll('button')).find((b) => b.textContent.includes('New YAML Template'));
      if (newBtn) newBtn.click();
      return { hasEditor: Boolean(editor), keys };
    })()`);
    await sleep(200);
    // If the starter-kind picker opened, confirm with the default installer starter.
    await cdp.eval(`(() => {
      if (document.querySelector('#studio-starter')) {
        const btn = Array.from(document.querySelectorAll('button')).find((b) => b.textContent.includes('Create Template'));
        if (btn) btn.click();
      }
    })()`);
    await cdp.waitFor(
      `Boolean(document.querySelector('#studio-yaml-editor') && !document.querySelector('#studio-yaml-editor').readOnly)`,
      3000,
    );
    const diagCheck = await cdp.eval(`(() => {
      const ta = document.querySelector('#studio-yaml-editor');
      if (!ta) return { ok: false, reason: 'no textarea' };
      const setter = Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, 'value').set;
      setter.call(ta, 'slug: BAD SLUG\\nname: "unclosed\\nextends: msi');
      ta.dispatchEvent(new Event('input', { bubbles: true }));
      return { ok: true, readOnly: ta.readOnly };
    })()`);
    await sleep(200);
    const diagCount = await cdp.eval(`document.querySelectorAll('[data-testid="yaml-diagnostics"] .rmm-yaml-diag-row').length`);
    await cdp.eval(`(() => {
      const ta = document.querySelector('#studio-yaml-editor');
      if (!ta) return;
      ta.focus();
      ta.setSelectionRange(ta.value.length, ta.value.length);
      ta.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', ctrlKey: true, bubbles: true }));
    })()`);
    await sleep(200);
    const acCount = await cdp.eval(`document.querySelectorAll('[data-testid="yaml-autocomplete"] .rmm-yaml-ac-item').length`);
    const studioOk = yamlCheck?.hasEditor && yamlCheck?.keys >= 3 && diagCheck?.ok && diagCount >= 2 && acCount >= 1;
    record(
      'ui.interactive.yaml_studio',
      studioOk ? 'pass' : 'fail',
      `highlightKeys=${yamlCheck?.keys}, liveDiags=${diagCount}, acItems=${acCount}`,
    );

    // 6. Interactive check: Settings view WiX MSI + Self-Hosted RustDesk Relay tile
    await cdp.eval(`document.querySelector('a[href="#settings"]')?.click()`);
    await sleep(500);
    const settingsInfo = await cdp.eval(`(() => {
      const msiLink = document.querySelector('a[href="/api/v1/agent-installer/windows/amd64"]');
      const rdKey = document.querySelector('#settings-rd-key')?.value || '';
      const rdCfg = document.querySelector('#settings-rd-cfg')?.value || '';
      const rdUri = document.querySelector('a[href^="rustdesk://config/"]')?.getAttribute('href') || '';
      return {
        hasMsi: Boolean(msiLink),
        rdKeyLen: rdKey && !rdKey.includes('Waiting') ? rdKey.length : 0,
        hasRdCfg: Boolean(rdCfg && rdCfg !== 'Not configured'),
        hasRdUri: Boolean(rdUri),
      };
    })()`);

    // 6b. Interactive check: Console i18n en -> es -> en switch + /api/v1/ui/prefs persistence
    const langBefore = await cdp.eval(`document.documentElement.lang`);
    await cdp.eval(`document.querySelector('button[data-testid="locale-switcher"]')?.click()`);
    await sleep(400);
    const esCheck = await cdp.eval(`(async () => {
      const lang = document.documentElement.lang;
      const h1 = document.querySelector('main h1')?.textContent?.trim() || '';
      const prefsResp = await fetch('/api/v1/ui/prefs');
      const prefs = await prefsResp.json();
      return { lang, h1, apiLocale: prefs.locale };
    })()`);
    if (args.screenshotsDir && esCheck?.lang === 'es') {
      const shotEs = await cdp.send('Page.captureScreenshot', { format: 'png' });
      fs.writeFileSync(path.join(args.screenshotsDir, 'settings-es.png'), Buffer.from(shotEs.data, 'base64'));
    }
    const localeOk =
      langBefore === 'en' &&
      esCheck?.lang === 'es' &&
      esCheck?.apiLocale === 'es' &&
      esCheck?.h1.includes('Ajustes de Consola');
    record(
      'ui.interactive.locale_switch',
      localeOk ? 'pass' : 'fail',
      `${langBefore} -> ${esCheck?.lang} (api=${esCheck?.apiLocale}, h1="${esCheck?.h1}")`,
    );

    // 6b2. i18n overflow, badge bounds, toast language & +40% pseudolocale wrapping check
    if (esCheck?.lang === 'es') {
      const i18nLayout = await cdp.eval(`(() => {
        const nav = document.querySelector('nav.cds--side-nav');
        const navRect = nav ? nav.getBoundingClientRect() : null;
        const measure = () => {
          const clippedLinks = [];
          const clippedBadges = [];
          if (!nav || !navRect) return { ok: false, reason: 'no nav' };
          for (const link of nav.querySelectorAll('a.cds--side-nav__link')) {
            const lr = link.getBoundingClientRect();
            const txt = link.querySelector('.cds--side-nav__link-text');
            if (txt && txt.scrollWidth > txt.clientWidth + 1) {
              clippedLinks.push((link.textContent || '').trim().slice(0, 40));
            }
            if (lr.right > navRect.right + 1) {
              clippedLinks.push('outside:' + (link.textContent || '').trim().slice(0, 30));
            }
            const badge = link.querySelector('.rmm-nav-count');
            if (badge) {
              const br = badge.getBoundingClientRect();
              if (br.right > navRect.right + 1 || br.width < 12) {
                clippedBadges.push((link.textContent || '').trim().slice(0, 30));
              }
            }
          }
          const pageOverflow = document.documentElement.scrollWidth > window.innerWidth + 1;
          return { clippedLinks, clippedBadges, pageOverflow };
        };
        const esMeasure = measure();
        const toastEl = document.querySelector('.cds--toast-notification__title');
        const toastTitle = toastEl ? toastEl.textContent.trim() : '';
        // +40% pseudolocale stress test on SideNav labels (restored immediately)
        const labels = Array.from(document.querySelectorAll('.rmm-nav-label'));
        const orig = labels.map((el) => el.textContent);
        labels.forEach((el) => {
          const t = el.textContent || '';
          el.textContent = t + ' ' + 'extra'.repeat(Math.max(1, Math.ceil((t.length * 0.4) / 5))).slice(0, Math.ceil(t.length * 0.4));
        });
        const pseudoMeasure = measure();
        labels.forEach((el, i) => { el.textContent = orig[i]; });
        return { esMeasure, pseudoMeasure, toastTitle };
      })()`);
      const toastOk = (i18nLayout?.toastTitle || '').includes('Idioma cambiado');
      const esOk =
        i18nLayout?.esMeasure?.clippedLinks?.length === 0 &&
        i18nLayout?.esMeasure?.clippedBadges?.length === 0 &&
        !i18nLayout?.esMeasure?.pageOverflow;
      const pseudoOk =
        i18nLayout?.pseudoMeasure?.clippedLinks?.length === 0 &&
        i18nLayout?.pseudoMeasure?.clippedBadges?.length === 0 &&
        !i18nLayout?.pseudoMeasure?.pageOverflow;
      record(
        'ui.i18n.no_overflow',
        esOk && pseudoOk && toastOk ? 'pass' : 'fail',
        `es=${esOk} pseudo+40%=${pseudoOk} toast="${i18nLayout?.toastTitle}" clipped=${JSON.stringify({ es: i18nLayout?.esMeasure, pseudo: i18nLayout?.pseudoMeasure })}`,
      );
    }
    // Switch back to en so default locale is restored
    if (esCheck?.lang === 'es') {
      await cdp.eval(`document.querySelector('button[data-testid="locale-switcher"]')?.click()`);
      await sleep(300);
    }

    // 6c. Interactive check: Direct per-page Manual link deep-links to User Manual section
    await cdp.eval(`document.querySelector('a[href="#monitor"]')?.click()`);
    await sleep(300);
    const clickedHelp = await cdp.eval(`(() => {
      const btn = document.querySelector('[data-help-link="monitor"]');
      if (!btn) return false;
      btn.click();
      return true;
    })()`);
    await sleep(350);
    const manualJump = await cdp.eval(`(() => {
      const h1 = document.querySelector('h1.rmm-page-title')?.textContent?.trim() || '';
      const sec = document.querySelector('[data-manual-section="monitor"]');
      const highlighted = Boolean(sec && sec.textContent.includes('Selected page'));
      return { h1, hasSec: Boolean(sec), highlighted };
    })()`);
    const manualOk = clickedHelp && manualJump?.h1.includes('User Manual') && manualJump?.hasSec && manualJump?.highlighted;
    record(
      'ui.interactive.manual_deeplink',
      manualOk ? 'pass' : 'fail',
      `monitor -> "${manualJump?.h1}" (section=${manualJump?.hasSec}, selected=${manualJump?.highlighted})`,
    );

    // 6d. Interactive check: GET query params preserve exact view & manual location across reload
    const deepUrl = `${baseUrl}/?view=docs&doc=studio&tab=examples&ex=innosetup`;
    await cdp.send('Page.navigate', { url: deepUrl });
    await sleep(600);
    await cdp.send('Page.reload', { ignoreCache: false });
    await sleep(700);
    const reloadCheck = await cdp.eval(`(() => {
      const search = window.location.search;
      const h2 = document.querySelector('[data-manual-section="studio"] h2')?.textContent?.trim() || '';
      const activeTab = document.querySelector('[data-manual-section="studio"] button[role="tab"][aria-selected="true"]')?.textContent?.trim() || '';
      const exTitle = document.querySelector('[data-manual-section="studio"] [role="tabpanel"]:not([hidden]) h3')?.textContent?.trim() || '';
      return { search, h2, activeTab, exTitle };
    })()`);
    const reloadOk =
      reloadCheck?.search.includes('view=docs') &&
      reloadCheck?.search.includes('doc=studio') &&
      reloadCheck?.search.includes('tab=examples') &&
      reloadCheck?.search.includes('ex=innosetup') &&
      reloadCheck?.h2.includes('YAML Template Studio') &&
      reloadCheck?.activeTab.includes('Examples') &&
      reloadCheck?.exTitle.toLowerCase().includes('innosetup');
    record(
      'ui.interactive.url_reload_persistence',
      reloadOk ? 'pass' : 'fail',
      `${reloadCheck?.search} | "${reloadCheck?.h2}" | tab="${reloadCheck?.activeTab}" | "${reloadCheck?.exTitle}"`,
    );
    // 6e. Interactive check: Branding section renders & applies live Light/Dark custom colors
    await cdp.eval(`document.querySelector('a[href="#settings"]')?.click()`);
    await sleep(400);
    const brandTest = await cdp.eval(`(async () => {
      const sec = document.querySelector('[data-testid="branding-section"]');
      if (!sec) return { ok: false, reason: 'missing branding section' };
      const postRes = await fetch('/api/v1/ui/branding', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          light_primary: '#6929c4',
          light_secondary: '#1192e8',
          dark_primary: '#a56eff',
          dark_secondary: '#33b1ff',
        }),
      });
      const updated = await postRes.json();
      const lpInput = document.querySelector('#brand-light-primary');
      const ok = postRes.ok && updated.light_primary === '#6929c4' && Boolean(lpInput);
      // Reset back to Carbon defaults so live instance stays clean
      await fetch('/api/v1/ui/branding', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ reset: true }),
      });
      return { ok, lp: updated.light_primary, dp: updated.dark_primary };
    })()`);
    record(
      'ui.interactive.branding',
      brandTest?.ok ? 'pass' : 'fail',
      JSON.stringify(brandTest),
    );

    if (args.expectMsi) {
      record('ui.settings.wix_msi_link', settingsInfo.hasMsi ? 'pass' : 'fail', `msi_link=${settingsInfo.hasMsi}`);
    } else {
      record('ui.settings.wix_msi_link', 'pass', `msi_link=${settingsInfo.hasMsi} (optional)`);
    }
    const verCheck = await cdp.eval(`(async () => {
      const resp = await fetch('/api/v1/agent-releases/builtin', { credentials: 'same-origin' });
      const data = await resp.json();
      const sv = data.server_version || '';
      const rels = Array.isArray(data.releases) ? data.releases : [];
      const relMatch = rels.length > 0 && rels.every((r) => r.version === sv);
      const msiMatch = !data.msi || data.msi.version === sv;
      return { server_version: sv, msi_version: data.msi?.version || '', count: rels.length, relMatch, msiMatch };
    })()`);
    record(
      'ui.settings.agent_version_match',
      verCheck?.server_version === '0.6.0' && verCheck?.relMatch && verCheck?.msiMatch ? 'pass' : 'fail',
      JSON.stringify(verCheck),
    );
    if (args.expectRelay) {
      const rdOk = settingsInfo.rdKeyLen > 10 && settingsInfo.hasRdCfg && settingsInfo.hasRdUri;
      record('ui.settings.rustdesk_relay', rdOk ? 'pass' : 'fail', JSON.stringify(settingsInfo));
    } else {
      record('ui.settings.rustdesk_relay', 'pass', JSON.stringify(settingsInfo));
    }

    // 7. Strict runtime hygiene gates (0 JS exceptions, 0 console.error, 0 HTTP 5xx/404)
    record(
      'ui.hygiene.no_js_exceptions',
      uncaughtExceptions.length === 0 ? 'pass' : 'fail',
      uncaughtExceptions.length === 0 ? '0 uncaught exceptions' : uncaughtExceptions.slice(0, 3).join(' | '),
    );
    record(
      'ui.hygiene.no_console_errors',
      consoleErrors.length === 0 ? 'pass' : 'fail',
      consoleErrors.length === 0 ? '0 console.error messages' : consoleErrors.slice(0, 3).join(' | '),
    );
    record(
      'ui.hygiene.no_http_errors',
      badHttpResponses.length === 0 ? 'pass' : 'fail',
      badHttpResponses.length === 0 ? '0 failed API/asset requests' : badHttpResponses.slice(0, 4).join(' | '),
    );

    return finish(args, checks);
  } finally {
    cdp?.close();
    if (chromeProc && !chromeProc.killed) {
      chromeProc.kill('SIGTERM');
      await sleep(300);
      try { chromeProc.kill('SIGKILL'); } catch { /* ignore */ }
    }
    fs.rmSync(profileDir, { recursive: true, force: true });
  }
}

function finish(args, checks) {
  const failed = checks.filter((c) => c.status === 'fail');
  const report = {
    target: 'ui-cdp',
    passed: checks.filter((c) => c.status === 'pass').length,
    failed: failed.length,
    skipped: checks.filter((c) => c.status === 'skip').length,
    checks,
  };
  if (args.report) {
    fs.mkdirSync(path.dirname(args.report) || '.', { recursive: true });
    fs.writeFileSync(args.report, JSON.stringify(report, null, 2));
  }
  console.log(`[ui-cdp] summary: ${report.passed} passed, ${report.failed} failed, ${report.skipped} skipped`);
  process.exit(failed.length === 0 ? 0 : 1);
}

main().catch((err) => {
  console.error('[ui-cdp] FATAL:', err);
  process.exit(1);
});
