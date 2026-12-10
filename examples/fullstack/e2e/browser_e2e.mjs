import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import fs from 'node:fs';
import { createServer } from 'node:http';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const exampleDir = path.resolve(__dirname, '..');
const backendDir = path.join(exampleDir, 'backend');
const frontendDir = path.join(exampleDir, 'frontend');
const contractsDir = path.join(exampleDir, 'contracts');
const repoRoot = path.resolve(exampleDir, '..', '..');

const CHROME_BIN =
  process.env.GOORT_CHROME_BIN ||
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const CHROME_VERSION = process.env.GOORT_CHROME_VERSION || '158.0.8127.109';
const SECRET_SENTINEL = `GOORT_SYNTHETIC_SENTINEL_${randomUUID()}`;
const TOKEN_ALPHA_WRITER = 'fixture-token-alpha-writer';
const TOKEN_ALPHA_READER = 'fixture-token-alpha-reader';

function getFreePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      const port = typeof addr === 'object' && addr ? addr.port : 0;
      srv.close((err) => (err ? reject(err) : resolve(port)));
    });
  });
}

async function waitForHttp(url, timeoutMs = 15000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(url);
      if (res.ok || res.status === 401 || res.status === 404) {
        return;
      }
    } catch {
      // retry
    }
    await new Promise((r) => setTimeout(r, 150));
  }
  throw new Error(`Timed out waiting for ${url}`);
}

async function stopChild(proc) {
  if (!proc || proc.exitCode !== null || proc.signalCode !== null) return;
  const exited = new Promise((resolve) => proc.once('exit', resolve));
  const timer = setTimeout(() => proc.kill('SIGKILL'), 3000);
  proc.kill('SIGTERM');
  await exited;
  clearTimeout(timer);
}

class CDPClient {
  constructor(wsUrl) {
    this.ws = new WebSocket(wsUrl);
    this.nextId = 1;
    this.pending = new Map();
    this.events = [];
    this.listeners = new Map();
  }

  async connect() {
    await new Promise((resolve, reject) => {
      this.ws.addEventListener('open', resolve, { once: true });
      this.ws.addEventListener('error', reject, { once: true });
    });
    this.ws.addEventListener('message', (ev) => {
      const msg = JSON.parse(String(ev.data));
      if (msg.id) {
        const entry = this.pending.get(msg.id);
        if (entry) {
          this.pending.delete(msg.id);
          if (msg.error) entry.reject(new Error(JSON.stringify(msg.error)));
          else entry.resolve(msg.result);
        }
      } else if (msg.method) {
        this.events.push(msg);
        const fns = this.listeners.get(msg.method) || [];
        for (const fn of fns) fn(msg.params);
      }
    });
  }

  on(method, fn) {
    if (!this.listeners.has(method)) this.listeners.set(msgMethodKey(method), []);
    this.listeners.get(msgMethodKey(method)).push(fn);
  }

  send(method, params = {}) {
    const id = this.nextId++;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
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
      throw new Error(`Browser eval exception: ${JSON.stringify(res.exceptionDetails)}`);
    }
    return res.result?.value;
  }

  close() {
    this.ws.close();
  }
}

function msgMethodKey(m) {
  return m;
}

async function waitForCond(fn, timeoutMs = 10000, label = 'condition') {
  const deadline = Date.now() + timeoutMs;
  let last;
  while (Date.now() < deadline) {
    last = await fn();
    if (last) return last;
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`Timed out waiting for ${label} (last=${JSON.stringify(last)})`);
}

async function launchChrome(url) {
  if (!fs.existsSync(CHROME_BIN)) {
    throw new Error(`BLOCKED: Google Chrome not found at ${CHROME_BIN}`);
  }
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'goort-chrome-p1b2a-'));
  const chromeProc = spawn(
    CHROME_BIN,
    [
      '--headless=new',
      '--disable-gpu',
      '--no-sandbox',
      '--remote-debugging-port=0',
      `--user-data-dir=${userDataDir}`,
      url,
    ],
    { stdio: ['ignore', 'pipe', 'pipe'] },
  );

  let stderr = '';
  chromeProc.stderr.on('data', (d) => {
    stderr += d.toString();
  });

  let cdp;
  async function cleanup() {
    cdp?.close();
    await stopChild(chromeProc);
    fs.rmSync(userDataDir, { recursive: true, force: true });
  }
  try {
    const wsEndpoint = await waitForCond(() => {
      const m = stderr.match(/DevTools listening on (ws:\/\/[^\s]+)/);
      return m ? m[1] : null;
    }, 10000, 'Chrome DevTools URL');

    const portMatch = wsEndpoint.match(/:(\d+)\//);
    const debugPort = portMatch[1];
    const pages = await waitForCond(async () => {
      try {
        const r = await fetch(`http://127.0.0.1:${debugPort}/json/list`);
        const list = await r.json();
        return list.find((p) => p.type === 'page');
      } catch {
        return null;
      }
    }, 10000, 'Chrome page target');

    cdp = new CDPClient(pages.webSocketDebuggerUrl);
    await cdp.connect();
    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');
    await cdp.send('Network.enable');

    const version = (await cdp.send('Browser.getVersion')).product;
    assert.equal(version, `Chrome/${CHROME_VERSION}`, 'BLOCKED: unexpected Chrome version');
    return { cdp, cleanup, version };
  } catch (error) {
    await cleanup();
    throw error;
  }
}

async function startStack(backendBin, authMode, goLogBuf) {
  const backendPort = await getFreePort();
  const backendAddr = `127.0.0.1:${backendPort}`;
  const backendUrl = `http://${backendAddr}`;

  const goProc = spawn(backendBin, [`--addr=${backendAddr}`, `--auth-mode=${authMode}`], {
    cwd: backendDir,
    env: {
      ...process.env,
      GOORT_EXAMPLE_SECRET: SECRET_SENTINEL,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  goProc.stdout.on('data', (d) => goLogBuf.push(d.toString()));
  goProc.stderr.on('data', (d) => goLogBuf.push(d.toString()));

  try {
    await waitForHttp(`${backendUrl}/api/health`);
    const vite = await startVite(backendUrl, goLogBuf);
    return { viteUrl: vite.url, stop: () => Promise.all([vite.stop(), stopChild(goProc)]) };
  } catch (error) {
    await stopChild(goProc);
    throw error;
  }
}

async function startVite(backendUrl, logs) {
  const vitePort = await getFreePort();
  const url = `http://127.0.0.1:${vitePort}`;
  const viteBin = path.join(frontendDir, 'node_modules', '.bin', 'vite');
  const proc = spawn(viteBin, ['--host', '127.0.0.1', '--port', String(vitePort), '--strictPort'], {
    cwd: frontendDir,
    env: { ...process.env, GOORT_BACKEND_URL: backendUrl, VITE_PORT: String(vitePort) },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  proc.stdout.on('data', (d) => logs.push(d.toString()));
  proc.stderr.on('data', (d) => logs.push(d.toString()));
  try {
    await waitForHttp(url);
    return { url, stop: () => stopChild(proc) };
  } catch (error) {
    await stopChild(proc);
    throw error;
  }
}

async function checkProxy(logs) {
  const upstream = createServer((request, response) => {
    const { host, origin, cookie, authorization } = request.headers;
    response.setHeader('content-type', 'application/json');
    response.end(JSON.stringify({ target: request.url, host, origin, cookie, authorization }));
  });
  await new Promise((resolve, reject) => {
    upstream.once('error', reject);
    upstream.listen(0, '127.0.0.1', resolve);
  });
  let vite;
  try {
    vite = await startVite(`http://127.0.0.1:${upstream.address().port}`, logs);
    const target = '/api/proxy-check?filter=a%2Fb&filter=two';
    const origin = 'https://fixture-origin.example.test';
    const cookie = 'fixture-probe=one';
    const authorization = 'Bearer fixture-probe';
    const response = await fetch(vite.url + target, { headers: { origin, cookie, authorization } });
    assert.equal(response.status, 200);
    assert.deepEqual(await response.json(), { target, host: new URL(vite.url).host, origin, cookie, authorization });
    assert.notEqual(response.headers.get('access-control-allow-origin'), '*');
    return { http: response.status, target, hostPreserved: true, originPreserved: true,
      cookiePreserved: true, authorizationPreserved: true, wildcardCors: false };
  } finally {
    await vite?.stop();
    await new Promise((resolve) => upstream.close(resolve));
  }
}

function scanDirForSecret(dir, sentinel) {
  const hits = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === 'node_modules' || entry.name === '.git') continue;
      hits.push(...scanDirForSecret(full, sentinel));
    } else if (entry.isFile()) {
      const txt = fs.readFileSync(full, 'utf8');
      if (txt.includes(sentinel) || txt.includes(TOKEN_ALPHA_WRITER)) {
        hits.push(full);
      }
    }
  }
  return hits;
}

async function setInput(cdp, testId, value) {
  await cdp.eval(`(() => {
    const el = document.querySelector('[data-testid="${testId}"]');
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
    setter.call(el, ${JSON.stringify(value)});
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
  })()`);
}

async function click(cdp, testId) {
  await cdp.eval(`document.querySelector('[data-testid="${testId}"]').click()`);
}

async function textOf(cdp, testId) {
  return cdp.eval(`document.querySelector('[data-testid="${testId}"]')?.textContent ?? ''`);
}

function observeApi(cdp, origin) {
  const requests = new Map();
  const responses = [];
  cdp.on('Network.requestWillBeSent', ({ requestId, request }) => {
    const url = new URL(request.url);
    if (url.origin !== origin || !url.pathname.startsWith('/api/')) return;
    assert.ok(!request.url.includes(TOKEN_ALPHA_WRITER) && !request.url.includes(SECRET_SENTINEL),
      'credentials must stay out of request URLs');
    requests.set(requestId, { path: url.pathname, method: request.method, headers: request.headers });
  });
  cdp.on('Network.responseReceived', ({ requestId, response }) => {
    const request = requests.get(requestId);
    if (request) responses.push({ ...request, status: response.status, requestId });
  });
  return async (method, pathname, status) => {
    const response = await waitForCond(() => {
      const index = responses.findIndex((r) => r.method === method && r.path === pathname);
      return index < 0 ? null : responses.splice(index, 1)[0];
    }, 5000, `${method} ${pathname} HTTP response`);
    assert.equal(response.status, status);
    return response;
  };
}

async function main() {
  const outIdx = process.argv.indexOf('--out');
  const outPath =
    outIdx >= 0 && process.argv[outIdx + 1]
      ? path.resolve(process.argv[outIdx + 1])
      : path.join(repoRoot, 'docs/evidence/p1b2a/browser-results.json');

  const tmpBinDir = fs.mkdtempSync(path.join(os.tmpdir(), 'goort-p1b2a-bin-'));
  const backendBin = path.join(tmpBinDir, 'server');
  const goLogBuf = [];

  try {
    // Build standalone backend binary
    await new Promise((resolve, reject) => {
      const b = spawn('go', ['build', '-mod=readonly', '-o', backendBin, './cmd/server'], {
        cwd: backendDir,
        env: { ...process.env, GOWORK: 'off' },
        stdio: 'inherit',
      });
      b.on('exit', (code) => (code === 0 ? resolve() : reject(new Error(`go build failed: ${code}`))));
    });

    const results = {
      chromeVersion: '',
      bearerProfile: {},
      cookieProfile: {},
      secretScan: {},
    };

    // 1. Bearer profile in real headless Chrome
    const bearerStack = await startStack(backendBin, 'bearer', goLogBuf);
    try {
      const chrome = await launchChrome(`${bearerStack.viteUrl}/?profile=bearer`);
      try {
        results.chromeVersion = chrome.version;
        const response = observeApi(chrome.cdp, bearerStack.viteUrl);
        const taskPath = '/api/tenants/tenant-alpha/tasks';

        await waitForCond(async () => (await textOf(chrome.cdp, 'health-out')) === 'idle', 5000, 'UI mount');

        // Public health: no Authorization header
        await click(chrome.cdp, 'health-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'health-out')) === 'ok (bearer)', 5000, 'health');
        const healthReq = await response('GET', '/api/health', 200);
        assert.equal(healthReq.headers.Authorization || healthReq.headers.authorization, undefined);
        results.bearerProfile.publicHealth = { http: healthReq.status, sdk: 'ok', authorizationHeader: false };

        // Auth missing token -> 401
        await click(chrome.cdp, 'whoami-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'error-out')).includes('[401]'), 5000, 'unauth 401');
        results.bearerProfile.missingAuth = { http: (await response('GET', '/api/me', 401)).status, sdk: await textOf(chrome.cdp, 'error-out') };
        await setInput(chrome.cdp, 'token-input', SECRET_SENTINEL);
        await click(chrome.cdp, 'whoami-btn');
        const denied = await response('GET', '/api/me', 401);
        const invalidError = await waitForCond(async () => {
          const error = await textOf(chrome.cdp, 'error-out');
          return error.includes('[401]') && error;
        }, 5000, 'invalid credential');
        assert.ok(!invalidError.includes(SECRET_SENTINEL), 'rendered auth error exposed secret');
        results.bearerProfile.invalidAuth = { http: denied.status, sdk: invalidError };

        // Valid bearer token -> /api/me 200 (token not in URL)
        await setInput(chrome.cdp, 'token-input', TOKEN_ALPHA_WRITER);
        await click(chrome.cdp, 'whoami-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'whoami-out')) === 'alpha-writer (bearer)', 5000, 'whoami');
        results.bearerProfile.authenticatedWhoami = {
          http: (await response('GET', '/api/me', 200)).status,
          sdk: 'alpha-writer (bearer)',
        };

        // List tenant-alpha -> exact int64 > 2^53 + optional note
        await click(chrome.cdp, 'list-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'tasks-list')).includes('9007199254740993'), 5000, 'int64 list');
        const list = await response('GET', taskPath, 200);
        assert.match(await textOf(chrome.cdp, 'tasks-list'), /Seeded with int64/);
        const listWire = await chrome.cdp.send('Network.getResponseBody', { requestId: list.requestId });
        assert.equal(JSON.parse(listWire.body).items[0].id, '9007199254740993');
        results.bearerProfile.list = { http: list.status, sdk: 'ok', id: '9007199254740993', notePresent: true };

        // Client-side validation_error before fetch (fetchCount unchanged)
        const countBeforeInvalid = Number(await textOf(chrome.cdp, 'fetch-count'));
        await setInput(chrome.cdp, 'title-input', 'ab');
        await click(chrome.cdp, 'create-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'error-out')).startsWith('validation_error'), 5000, 'validation_error');
        const countAfterInvalid = Number(await textOf(chrome.cdp, 'fetch-count'));
        assert.equal(countAfterInvalid, countBeforeInvalid, 'validation_error must occur before fetch');
        results.bearerProfile.clientValidationBeforeFetch = true;

        // Duplicate title -> 409 known_problem TASK_DUPLICATE
        await setInput(chrome.cdp, 'title-input', 'Verify contract snapshot');
        await click(chrome.cdp, 'create-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'error-out')).startsWith('known_problem [409] TASK_DUPLICATE'), 5000, '409 duplicate');
        results.bearerProfile.knownProblem = { http: (await response('POST', taskPath, 409)).status, sdk: await textOf(chrome.cdp, 'error-out') };

        // Valid create without note
        await setInput(chrome.cdp, 'title-input', 'Browser created task');
        await setInput(chrome.cdp, 'note-input', '');
        await click(chrome.cdp, 'create-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'tasks-list')).includes('Browser created task'), 5000, 'create task');
        const create = await response('POST', taskPath, 201);
        await response('GET', taskPath, 200);
        const createWire = await chrome.cdp.send('Network.getResponseBody', { requestId: create.requestId });
        assert.equal(Object.hasOwn(JSON.parse(createWire.body).item, 'note'), false);
        results.bearerProfile.create = { http: create.status, sdk: 'ok', noteOmitted: true };

        const nullResult = await chrome.cdp.eval(`(async () => {
          const { createApiClient } = await import('/src/gen/sdk-bearer/index.ts');
          const client = createApiClient({
            baseUrl: location.origin, getBearerToken: () => ${JSON.stringify(TOKEN_ALPHA_WRITER)},
          });
          return client.tasksCreate({
            path: { tenantId: 'tenant-alpha' }, body: { title: 'Explicit null note', note: null },
          });
        })()`);
        assert.equal(nullResult.ok, true);
        assert.equal(Object.hasOwn(nullResult.data.item, 'note'), false);
        results.bearerProfile.explicitNullNote = { http: (await response('POST', taskPath, 201)).status,
          sdk: 'ok', noteOmittedOnOutput: true };

        // Cross-tenant access -> 403
        await setInput(chrome.cdp, 'tenant-input', 'tenant-beta');
        await click(chrome.cdp, 'list-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'error-out')).includes('[403]'), 5000, 'cross-tenant 403');
        results.bearerProfile.crossTenant = { http: (await response('GET', '/api/tenants/tenant-beta/tasks', 403)).status, sdk: await textOf(chrome.cdp, 'error-out') };

        // Insufficient permission (alpha-reader creating in tenant-alpha) -> 403
        await setInput(chrome.cdp, 'tenant-input', 'tenant-alpha');
        await setInput(chrome.cdp, 'token-input', TOKEN_ALPHA_READER);
        await setInput(chrome.cdp, 'title-input', 'Reader cannot write');
        await click(chrome.cdp, 'create-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'error-out')).includes('[403]'), 5000, 'insufficient perm 403');
        results.bearerProfile.insufficientPermission = { http: (await response('POST', taskPath, 403)).status, sdk: await textOf(chrome.cdp, 'error-out') };

        // AbortSignal -> aborted
        await setInput(chrome.cdp, 'token-input', TOKEN_ALPHA_WRITER);
        await click(chrome.cdp, 'abort-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'error-out')) === 'aborted', 5000, 'abort');
        results.bearerProfile.abortSignalHandled = true;

        // Runtime-invalid response intercepted via CDP Fetch -> decode_error
        await chrome.cdp.send('Fetch.enable', { patterns: [{ urlPattern: '*/api/tenants/tenant-alpha/tasks*' }] });
        chrome.cdp.on('Fetch.requestPaused', async (ev) => {
          await chrome.cdp.send('Fetch.fulfillRequest', {
            requestId: ev.requestId,
            responseCode: 200,
            responseHeaders: [{ name: 'content-type', value: 'application/json' }],
            body: Buffer.from(JSON.stringify({ tenantId: 'tenant-alpha', items: [{ id: 'not-int64' }] })).toString('base64'),
          });
        });
        await click(chrome.cdp, 'list-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'error-out')).startsWith('decode_error'), 5000, 'decode_error');
        await chrome.cdp.send('Fetch.disable');
        results.bearerProfile.runtimeInvalidResponseRejected = true;

        // Verify sentinel absent from rendered DOM
        await setInput(chrome.cdp, 'token-input', '');
        const domHTML = await chrome.cdp.eval('document.documentElement.outerHTML');
        assert.ok(!domHTML.includes(SECRET_SENTINEL), 'secret sentinel must not appear in DOM');
      } finally {
        await chrome.cleanup();
      }
    } finally {
      await bearerStack.stop();
    }

    // 2. Cookie profile + same-origin proxy + CSRF protection
    const cookieStack = await startStack(backendBin, 'cookie', goLogBuf);
    try {
      const chrome = await launchChrome(`${cookieStack.viteUrl}/?profile=cookie`);
      try {
        const response = observeApi(chrome.cdp, cookieStack.viteUrl);
        await waitForCond(async () => (await textOf(chrome.cdp, 'health-out')) === 'idle', 5000, 'cookie UI mount');
        await setInput(chrome.cdp, 'token-input', TOKEN_ALPHA_WRITER);
        await click(chrome.cdp, 'cookie-login-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'status-out')).includes('alpha-writer'), 5000, 'cookie login');

        await click(chrome.cdp, 'whoami-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'whoami-out')) === 'alpha-writer (cookie)', 5000, 'cookie whoami');

        await setInput(chrome.cdp, 'title-input', 'Cookie created task');
        await click(chrome.cdp, 'create-btn');
        await waitForCond(async () => (await textOf(chrome.cdp, 'tasks-list')).includes('Cookie created task'), 5000, 'cookie create');
        const login = await response('POST', '/api/session/login', 200);
        const identity = await response('GET', '/api/me', 200);
        const create = await response('POST', '/api/tenants/tenant-alpha/tasks', 201);
        results.cookieProfile.sameOrigin = { login: login.status, whoami: identity.status, create: create.status, sdk: 'ok' };
      } finally {
        await chrome.cleanup();
      }

      // DEV-03b / DEV-03c: Real HTTP hostile Origin / Sec-Fetch-Site through Vite proxy must yield 403 CSRF_REJECTED
      const loginResp = await fetch(`${cookieStack.viteUrl}/api/session/login`, {
        method: 'POST',
        headers: { 'content-type': 'application/json', Origin: cookieStack.viteUrl },
        body: JSON.stringify({ token: TOKEN_ALPHA_WRITER }),
      });
      assert.equal(loginResp.status, 200);
      const setCookie = loginResp.headers.get('set-cookie') || '';
      assert.ok(setCookie.includes('HttpOnly') && setCookie.includes('SameSite=Lax'), 'HttpOnly SameSite=Lax required');
      const cookiePair = setCookie.split(';')[0];

      const hostileOriginResp = await fetch(`${cookieStack.viteUrl}/api/tenants/tenant-alpha/tasks`, {
        method: 'POST',
        headers: {
          'content-type': 'application/json',
          Cookie: cookiePair,
          Origin: 'https://evil.example.test',
        },
        body: JSON.stringify({ title: 'Hostile origin via proxy' }),
      });
      const hostileBody = await hostileOriginResp.text();
      assert.equal(hostileOriginResp.status, 403);
      assert.ok(hostileBody.includes('CSRF_REJECTED'));
      assert.notEqual(hostileOriginResp.headers.get('access-control-allow-origin'), '*');

      const crossSiteResp = await fetch(`${cookieStack.viteUrl}/api/tenants/tenant-alpha/tasks`, {
        method: 'POST',
        headers: {
          'content-type': 'application/json',
          Cookie: cookiePair,
          'Sec-Fetch-Site': 'cross-site',
        },
        body: JSON.stringify({ title: 'Cross-site via proxy' }),
      });
      assert.equal(crossSiteResp.status, 403);
      const crossSiteProblem = await crossSiteResp.json();
      assert.equal(crossSiteProblem.code, 'CSRF_REJECTED');
      results.cookieProfile.hostileOrigin = { http: hostileOriginResp.status, code: JSON.parse(hostileBody).code };
      results.cookieProfile.crossSite = { http: crossSiteResp.status, code: crossSiteProblem.code };
    } finally {
      await cookieStack.stop();
    }

    results.proxy = await checkProxy(goLogBuf);

    // DEV-05a: Verify synthetic secret sentinel & bearer token absent from dist, generated SDK, OpenAPI, and logs
    const distHits = scanDirForSecret(path.join(frontendDir, 'dist'), SECRET_SENTINEL);
    const genHits = scanDirForSecret(path.join(frontendDir, 'src', 'gen'), SECRET_SENTINEL);
    const oaHits = scanDirForSecret(contractsDir, SECRET_SENTINEL);
    const logText = goLogBuf.join('');
    assert.equal(distHits.length, 0, `secret/token leaked in dist: ${distHits}`);
    assert.equal(genHits.length, 0, `secret/token leaked in src/gen: ${genHits}`);
    assert.equal(oaHits.length, 0, `secret/token leaked in contracts: ${oaHits}`);
    assert.ok(!logText.includes(SECRET_SENTINEL) && !logText.includes(TOKEN_ALPHA_WRITER), 'secret/token leaked in server logs');
    results.secretScan = { distHits: 0, genHits: 0, openapiHits: 0, logLeak: false };

    fs.mkdirSync(path.dirname(outPath), { recursive: true });
    fs.writeFileSync(outPath, JSON.stringify(results, null, 2) + '\n');
    console.log('browser_e2e: ALL CHECKS PASSED');
  } finally {
    fs.rmSync(tmpBinDir, { recursive: true, force: true });
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
