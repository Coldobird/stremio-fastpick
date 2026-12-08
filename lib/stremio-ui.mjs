// Refreshes the stream list in the Stremio app, so a better pick found after the first answer shows up without
// reopening the title. Stremio's WebView is started with a local debug port (enableRefreshSetting below);
// its page exposes `core`, and Unload + Load of the details view makes Stremio ask every add-on again.
// Needs node's WebSocket (node 20: --experimental-websocket).
import { execFile } from 'node:child_process';

const POLICY_KEY = String.raw`HKCU\Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments`;
const POLICY = ['stremio-shell-ng.exe', '--remote-debugging-port=9223'];
const run = (cmd, args) => new Promise((resolve) => execFile(cmd, args, { windowsHide: true, timeout: 5000 }, (err, out) => resolve(err ? '' : String(out))));
const policyValue = async () => (await run('reg', ['query', POLICY_KEY, '/v', POLICY[0]])).match(/REG_SZ\s+(.*)/)?.[1]?.trim() || '';

// Windows: the setting that opens Stremio's debug port (scoped to stremio-shell-ng.exe by the WebView2 per-app
// policy; other options set for Stremio are kept). Takes effect the next time Stremio starts.
// Returns true if it had to be added.
export async function enableRefreshSetting() {
  const current = await policyValue();
  if (current.includes(POLICY[1])) return false;
  await run('reg', ['add', POLICY_KEY, '/v', POLICY[0], '/t', 'REG_SZ', '/d', `${current} ${POLICY[1]}`.trim(), '/f']);
  return true;
}

export async function disableRefreshSetting() {
  const rest = (await policyValue()).replace(POLICY[1], '').replace(/\s+/g, ' ').trim();
  await run('reg', rest ? ['add', POLICY_KEY, '/v', POLICY[0], '/t', 'REG_SZ', '/d', rest, '/f'] : ['delete', POLICY_KEY, '/v', POLICY[0], '/f']);
}

export class StremioUi {
  constructor(debugUrl = 'http://127.0.0.1:9223', timeoutMs = 4000) { Object.assign(this, { debugUrl, timeoutMs }); }

  get available() { return typeof WebSocket === 'function'; }

  // Whether the app can be refreshed (its debug port answers). Remembered for a few seconds.
  async reachable() {
    if (!this.available) return false;
    if (this.checked && Date.now() - this.checked.at < 5000) return this.checked.ok;
    const ok = await fetch(`${this.debugUrl}/json/version`, { signal: AbortSignal.timeout(500) }).then((r) => r.ok, () => false);
    this.checked = { ok, at: Date.now() };
    return ok;
  }

  // Why the list cannot be refreshed although the Stremio app is open, or null. A Stremio update can drop the
  // setting that opens its debug port: it is put back here, and works from Stremio's next start.
  // (Other options set for Stremio in that setting are kept.)
  async offReason() {
    if (process.platform !== 'win32' || !this.available || await this.reachable()) return null;
    if (!(await run('tasklist', ['/FI', `IMAGENAME eq ${POLICY[0]}`, '/NH'])).includes(POLICY[0])) return null;
    await enableRefreshSetting();
    return 'restart Stremio';
  }

  // Reloads the list only if that title's details page is what Stremio is showing. Returns what happened.
  async refresh(type, id) {
    return this.run(`(async () => {
      if (!location.hash.startsWith('#/detail/')) return 'not on a details page';
      const sel = (await core.getState('meta_details')).selected;
      if (!sel?.streamPath || sel.streamPath.type !== ${JSON.stringify(type)} || sel.streamPath.id !== ${JSON.stringify(id)}) return 'showing another title';
      core.dispatch({ action: 'Unload' }, 'meta_details');
      core.dispatch({ action: 'Load', args: { model: 'MetaDetails', args: sel } }, 'meta_details');
      return 'refreshed';
    })()`);
  }

  // Whether the app shows this title's page right now: true/false, or null when it cannot tell.
  async showing(type, id) {
    const r = await this.run(`(async () => {
      if (!location.hash.startsWith('#/detail/')) return 'no';
      const p = (await core.getState('meta_details')).selected?.streamPath;
      return p && p.type === ${JSON.stringify(type)} && p.id === ${JSON.stringify(id)} ? 'yes' : 'no';
    })()`);
    return r === 'yes' ? true : r === 'no' ? false : null;
  }

  async run(expression) {
    if (!this.available) return 'no WebSocket in this node';
    let page;
    try {
      // only Stremio's own page (web.stremio.com in the desktop app)
      page = (await (await fetch(`${this.debugUrl}/json/list`, { signal: AbortSignal.timeout(this.timeoutMs) })).json())
        .find((t) => t.type === 'page' && /^https:\/\/([a-z0-9-]+\.)*(stremio\.com|strem\.io)\//i.test(t.url));
    } catch { return 'Stremio debug port not reachable'; }
    return page ? this.evaluate(page.webSocketDebuggerUrl, expression) : 'no Stremio page';
  }

  evaluate(wsUrl, expression) {
    return new Promise((resolve) => {
      const ws = new WebSocket(wsUrl);
      const done = (r) => { clearTimeout(timer); try { ws.close(); } catch {} resolve(r); };
      const timer = setTimeout(() => done('timed out'), this.timeoutMs);
      ws.onerror = () => done('connection failed');
      ws.onopen = () => ws.send(JSON.stringify({ id: 1, method: 'Runtime.evaluate', params: { expression, awaitPromise: true, returnByValue: true } }));
      ws.onmessage = (e) => {
        const m = JSON.parse(e.data);
        if (m.id === 1) done(m.result?.result?.value ?? m.error?.message ?? 'no result');
      };
    });
  }
}
