// Throwaway screenshot-lab driver: isolated compose stack -> rmm-server -> local agent
// -> demo jobs -> headless chromium (CDP) console shots -> full cleanup.
import { execFile, spawn } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';

const ROOT = process.cwd();
const IMG = path.join(ROOT, 'docs', 'images');
const BASE = 'http://127.0.0.1:18090';
const AGENT_S = 'https://127.0.0.1:18443';
const ADMIN_EMAIL = 'admin@screenshotlab.local';
const ADMIN_PASS = 'ScreenshotLab#2026!';

const SECTIONS = [
  { view: 'endpoints', file: '01-endpoints-fleet.png' },
  { view: 'orgs', file: '02-organizations-groups.png' },
  { view: 'scripts', file: '03-remote-scripting.png' },
  { view: 'apps', file: '04-software-deployments.png' },
  { view: 'studio', file: '05-yaml-template-studio.png' },
  { view: 'registry', file: '06-security-admx-policies.png' },
  { view: 'secad', file: '07-endpoint-security-ad-mgmt.png' },
  { view: 'jitad', file: '08-active-directory-jit.png' },
  { view: 'updates', file: '09-windows-updates.png' },
  { view: 'live', file: '10-live-troubleshooting.png' },
  { view: 'monitor', file: '11-inventory-monitoring.png' },
  { view: 'jobs', file: '12-jobs-activity.png' },
  { view: 'auth', file: '13-auth-oidc-governance.png' },
];

let serverPid = 0;
let agentPid = 0;
let chromePid = 0;

function sh(cmd, args, opts = {}) {
  return new Promise((res, rej) => execFile(cmd, args, { cwd: ROOT, maxBuffer: 16 * 1024 * 1024, ...opts },
    (err, stdout, stderr) => {
      if (err) { err.shOut = String(stdout) + String(stderr); rej(err); } else res(String(stdout) + String(stderr));
    }));
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function retry(fn, n = 40, ms = 2000) {
  let last;
  for (let i = 0; i < n; i++) {
    try { const v = await fn(); if (v) return v; } catch (e) { last = e; }
    await sleep(ms);
  }
  throw last || new Error('retry exhausted');
}

function tcpOk(port) {
  return new Promise((res) => {
    const s = net.connect(port, '127.0.0.1');
    s.setTimeout(1500);
    s.on('connect', () => { s.destroy(); res(true); });
    s.on('error', () => res(false));
    s.on('timeout', () => { s.destroy(); res(false); });
  });
}

function tail(f, n) {
  try {
    const lines = fs.readFileSync(f, 'utf8').trimEnd().split('\n');
    return lines.slice(-n).join('\n');
  } catch (e) { return '(no ' + f + ': ' + String(e).slice(0, 60) + ')'; }
}

function spawnLogged(cmd, args, env, logPath) {
  const fd = fs.openSync(path.join(ROOT, logPath), 'a');
  const child = spawn(cmd, args, { cwd: ROOT, env: { ...process.env, ...env }, detached: true, stdio: ['ignore', fd, fd] });
  fs.closeSync(fd);
  child.unref();
  return child.pid;
}

async function killTree(pid) {
  if (!pid) return;
  try { process.kill(-pid, 'SIGTERM'); } catch (e) { try { process.kill(pid, 'SIGTERM'); } catch (e2) {} }
  await sleep(1200);
  try { process.kill(-pid, 'SIGKILL'); } catch (e) {}
  try { process.kill(pid, 'SIGKILL'); } catch (e) {}
}

async function main() {
  fs.mkdirSync(IMG, { recursive: true });
  fs.mkdirSync(path.join(ROOT, '.lab', 'agent-state'), { recursive: true });
  const compose = ['-f', '.lab/rmmshot.yml', '-p', 'rmmshot'];

  console.log('[1] starting throwaway infra (rmmshot)');
  console.log(await sh('docker', ['compose', ...compose, 'up', '-d'], { timeout: 180000 }));
  console.log('[2] waiting for pg+valkey healthy / swfs up');
  await retry(async () => {
    const out = await sh('docker', ['compose', ...compose, 'ps', '--format', '{{.Name}} {{.Status}}']);
    console.log('  ' + out.trim().replace(/\n/g, ' | '));
    return /healthy/.test(out) && /Up/.test(out) && !/starting/.test(out);
  }, 30, 3000);
  if (!(await retry(() => tcpOk(25432), 20, 1000))) throw new Error('postgres port 25432 never opened');

  console.log('[3] booting rmm-server on 18090/18443');
  serverPid = spawnLogged('./bin/rmm-server', [], {
    RMM_PG_DSN: 'postgres://rmm:rmm_shot_pw@127.0.0.1:25432/rmmshot?sslmode=disable',
    RMM_VALKEY_ADDR: '127.0.0.1:26379',
    RMM_S3_ENDPOINT: 'http://127.0.0.1:28333',
    RMM_S3_ACCESS_KEY: 'rmm-access-key',
    RMM_S3_SECRET_KEY: 'rmm-secret-key-change-in-prod',
    RMM_S3_BUCKET: 'rmm-artifacts',
    RMM_PUBLIC_HOST: '127.0.0.1',
    RMM_AGENT_LISTEN: '127.0.0.1:18443',
    RMM_ADMIN_LISTEN: '127.0.0.1:18090',
    RMM_ADMIN_EMAIL: ADMIN_EMAIL,
    RMM_ADMIN_PASSWORD: ADMIN_PASS,
  }, '.lab/server.log');
  console.log('  server pid ' + serverPid);
  await retry(async () => {
    const r = await fetch(BASE + '/api/v1/auth/status', { signal: AbortSignal.timeout(4000) });
    if (!r.ok) throw new Error('status ' + r.status);
    return true;
  }, 30, 1500);

  console.log('[4] console admin login (cookie)');
  let cookie = '';
  {
    const r = await fetch(BASE + '/api/v1/auth/login', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email: ADMIN_EMAIL, password: ADMIN_PASS }), signal: AbortSignal.timeout(8000),
    });
    if (!r.ok) throw new Error('login failed HTTP ' + r.status + ' :: ' + (await r.text()).slice(0, 250));
    const sc = typeof r.headers.getSetCookie === 'function' ? r.headers.getSetCookie() : [];
    cookie = sc.map((s) => s.split(';')[0]).join('; ');
  }
  const api = async (method, upath, body) => {
    const r = await fetch(BASE + upath, {
      method, headers: Object.assign({ Cookie: cookie }, body ? { 'Content-Type': 'application/json' } : {}),
      body: body ? JSON.stringify(body) : undefined, signal: AbortSignal.timeout(15000),
    });
    const txt = await r.text();
    if (!r.ok) throw new Error(upath + ' -> HTTP ' + r.status + ' :: ' + txt.slice(0, 200));
    return txt ? JSON.parse(txt) : null;
  };

  console.log('[5] enrollment token from server log');
  const m = tail('.lab/server.log', 400).match(/rmm_tok_[A-Za-z0-9_-]+/);
  if (!m) throw new Error('no bootstrap token found in server log');
  const token = m[0];

  const asArr = (j) => (Array.isArray(j) ? j : (j && (j.agents || j.items || j.results)) || []);
  let agents = asArr(await api('GET', '/api/v1/agents'));
  if (agents.length === 0) {
    console.log('[5] enrolling loopback linux agent (token ' + token.slice(0, 13) + '...)');
    console.log('  ' + (await sh('./bin/rmm-agent', ['enroll', '--server', AGENT_S, '--token', token, '--dir', '.lab/agent-state'], { timeout: 60000 })).trim().replace(/\n/g, ' / '));
    agentPid = spawnLogged('./bin/rmm-agent', ['run', '--dir', '.lab/agent-state'], {}, '.lab/agent.log');
    console.log('  agent run pid ' + agentPid);
  } else {
    console.log('[5] agents already present: ' + agents.length);
  }

  console.log('[6] waiting for agent online');
  let online = null;
  try {
    online = await retry(async () => {
      const list = asArr(await api('GET', '/api/v1/agents'));
      const hit = list.find((a) => a.online === true || a.status === 'online');
      if (!hit) throw new Error('none online yet (' + list.length + ' agents)');
      return hit;
    }, 25, 2000);
  } catch (e) { console.log('  ! no online agent after waits: ' + String(e).slice(0, 120)); }
  if (!online) online = asArr(await api('GET', '/api/v1/agents'))[0] || null;
  const agentId = online && (online.id || online.agent_id);

  if (agentId) {
    console.log('[6] seeding demo script jobs');
    for (const spec of [
      { shell: 'sh', body: 'echo "[rmm-screenshot-lab] fleet demo job"\nuname -a\nid' },
      { shell: 'sh', body: 'echo "[rmm-screenshot-lab] deliberately failing job"; exit 3' },
    ]) {
      try {
        const jr = await fetch(BASE + '/api/v1/jobs/script', {
          method: 'POST', headers: { 'Content-Type': 'application/json', Cookie: cookie },
          body: JSON.stringify({ agent_ids: [agentId], shell: spec.shell, body: spec.body }), signal: AbortSignal.timeout(15000),
        });
        console.log('  dispatch ' + jr.status + ' ' + (await jr.text()).slice(0, 120));
      } catch (e) { console.log('  dispatch err: ' + String(e).slice(0, 120)); }
      await sleep(1500);
    }
    for (const s of [
      { name: 'Disk usage report', shell: 'sh', body: 'df -h', description: 'Created by the screenshot-lab seeding.' },
      { name: 'Uptime & load', shell: 'sh', body: 'uptime', description: 'Created by the screenshot-lab seeding.' },
    ]) {
      try {
        const r = await fetch(BASE + '/api/v1/scripts', {
          method: 'POST', headers: { 'Content-Type': 'application/json', Cookie: cookie },
          body: JSON.stringify(Object.assign({ run_as: 'system', timeout_seconds: 60 }, s)), signal: AbortSignal.timeout(10000),
        });
        console.log('  script ' + s.name + ': ' + r.status);
      } catch (e) { console.log('  script seed err: ' + String(e).slice(0, 100)); }
    }
    try {
      await retry(async () => {
        const list = asArr(await api('GET', '/api/v1/jobs'));
        const mine = list.filter((j) => ['succeeded', 'failed', 'timed_out'].includes(j.status));
        if (mine.length < 2) throw new Error('only ' + mine.length + ' finished');
        return true;
      }, 25, 2000);
    } catch (e) { console.log('  ! jobs did not finish: ' + String(e).slice(0, 120)); }
  }

  console.log('[7] launching chromium CDP :9777');
  chromePid = spawnLogged('/usr/bin/chromium', [
    '--headless=new', '--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage', '--hide-scrollbars',
    '--user-data-dir=.lab/chrome-profile', '--remote-debugging-port=9777', '--window-size=1680,950', 'about:blank',
  ], {}, '.lab/chrome.log');
  let target = null;
  for (let i = 0; i < 40 && !target; i++) {
    await sleep(1000);
    try {
      const t = await (await fetch('http://127.0.0.1:9777/json/list', { signal: AbortSignal.timeout(3000) })).json();
      target = t.find((x) => x.type === 'page' && x.webSocketDebuggerUrl);
    } catch (e) {}
  }
  if (!target) throw new Error('chromium debug target never appeared\n' + tail('.lab/chrome.log', 15));

  const ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((res, rej) => { ws.onopen = res; ws.onerror = () => rej(new Error('cdp connect error')); });
  let cdpId = 0;
  const pend = new Map();
  const events = [];
  ws.onmessage = (ev) => {
    const msg = JSON.parse(String(ev.data));
    if (msg.id && pend.has(msg.id)) {
      const p = pend.get(msg.id); pend.delete(msg.id);
      if (msg.error) p.rej(new Error(JSON.stringify(msg.error))); else p.res(msg.result);
    } else if (msg.method) events.push(msg.method);
  };
  const cdp = (method, params = {}) => new Promise((res, rej) => { const id = ++cdpId; pend.set(id, { res, rej }); ws.send(JSON.stringify({ id, method, params })); });
  async function waitEvent(method, ms = 20000) {
    const start = Date.now();
    while (Date.now() - start < ms) {
      const i = events.indexOf(method);
      if (i >= 0) { events.splice(i, 1); return; }
      await sleep(60);
    }
    throw new Error('timeout waiting ' + method);
  }
  const evl = async (expr) => {
    const r = await cdp('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) throw new Error('eval: ' + JSON.stringify(r.exceptionDetails.exception || r.exceptionDetails).slice(0, 200));
    return r.result && r.result.value;
  };

  await cdp('Page.enable');
  await cdp('Runtime.enable');
  await cdp('Emulation.setDeviceMetricsOverride', { width: 1680, height: 950, deviceScaleFactor: 2, mobile: false });

  let w = waitEvent('Page.loadEventFired');
  await cdp('Page.navigate', { url: BASE + '/' });
  await w.catch(() => sleep(3000));

  const loginStatus = await evl('(async()=>{const r=await fetch(' + JSON.stringify(BASE + '/api/v1/auth/login') +
    ',{method:"POST",credentials:"same-origin",headers:{"Content-Type":"application/json"},body:JSON.stringify({email:' +
    JSON.stringify(ADMIN_EMAIL) + ',password:' + JSON.stringify(ADMIN_PASS) + '})});return r.status})()');
  console.log('  browser login HTTP ' + loginStatus);
  if (Number(loginStatus) >= 400) throw new Error('console login failed: ' + loginStatus);

  await sleep(500);
  w = waitEvent('Page.loadEventFired');
  await cdp('Page.navigate', { url: BASE + '/' });
  await w.catch(() => sleep(3000));
  await sleep(2800);

  console.log('[8] capturing ' + SECTIONS.length + ' section screenshots');
  let count = 0;
  for (const s of SECTIONS) {
    const res = await evl('(()=>{try{if(typeof switchView==="function"){switchView(' + JSON.stringify(s.view) +
      ');return "ok"}return "no-switchView-fn"}catch(e){return String(e)}})()');
    if (res !== 'ok') console.log('  ! ' + s.view + ' switch warn: ' + res);
    await sleep(2000);
    const shot = await cdp('Page.captureScreenshot', { format: 'png' });
    fs.writeFileSync(path.join(IMG, s.file), Buffer.from(shot.data, 'base64'));
    count++;
    console.log('  OK ' + s.file + ' (' + fs.statSync(path.join(IMG, s.file)).size + ' B)');
  }
  try { await cdp('Browser.close'); } catch (e) {}
  await sleep(800);
  console.log('[9] captured ' + count + '/' + SECTIONS.length);
  return count === SECTIONS.length ? 0 : 2;
}

main().then((code) => { console.log('LAB-CODE ' + code); process.exitCode = code; })
  .catch((e) => {
    console.log('LAB-ERROR ' + String((e && e.stack) || e).split('\n').slice(0, 14).join('\n'));
    console.log('--- server.log tail\n' + tail('.lab/server.log', 35));
    console.log('--- agent.log tail\n' + tail('.lab/agent-state/agent.log', 20));
    console.log('--- agent runner tail\n' + tail('.lab/agent.log', 20));
    console.log('--- chrome.log tail\n' + tail('.lab/chrome.log', 20));
    if (e && e.shOut) console.log('--- cmd out tail\n' + String(e.shOut).split('\n').slice(-30).join('\n'));
    process.exitCode = 3;
  })
  .finally(async () => {
    await killTree(chromePid); await killTree(agentPid); await killTree(serverPid);
    try {
      console.log('[cleanup] docker compose down -v rmmshot');
      console.log(await sh('docker', ['compose', '-f', '.lab/rmmshot.yml', '-p', 'rmmshot', 'down', '-v', '--remove-orphans', '--timeout', '20'], { timeout: 120000 }));
    } catch (e) { console.log('[cleanup] compose down failed: ' + String(e).slice(0, 200)); }
    try { console.log('[verify] my listeners still bound?'); console.log(await sh('/usr/bin/ss', ['-tlnp', '(', 'opened', 'sport', '=', ':18090', 'or', 'sport', '=', ':18443', ')'])); } catch (e) {}
  });
