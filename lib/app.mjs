// Wires everything together; server.mjs only starts it. Tests build an App with fake URLs and fast timings.
import http from 'node:http';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { StremioServer, WarmPool } from './stremio.mjs';
import { Sources } from './sources.mjs';
import { SpeedCache, LineCapacity } from './speed.mjs';
import { SpeedTest } from './session.mjs';
import { presentStreams, refreshOffRow } from './present.mjs';
import { Settings } from './settings.mjs';
import { AudioCheck } from './audio.mjs';
import { configurePage } from './configure-page.mjs';
import { ShowHistory } from './show-history.mjs';

export const MANIFEST = {
  id: 'local.fastpick', version: JSON.parse(fs.readFileSync(new URL('../package.json', import.meta.url), 'utf8')).version, name: 'FastPick',
  description: 'Torrentio results tested for real download speed; best quality that will not buffer first.',
  resources: ['stream'], types: ['movie', 'series'], idPrefixes: ['tt'], catalogs: [],
  behaviorHints: { configurable: true, configurationRequired: false },
};
// Verdicts that come from a measurement (the list shows something better than "Testing…").
const MEASURED = new Set(['safe', 'border', 'wait', 'slow']);
// Tests stopped for these reasons have nothing new to show.
const STOPPED_FROM_OUTSIDE = new Set(['you started playing', 'shutting down', 'you opened another title', 'settings changed', 'you left the title']);

const REFRESH_RETRY_MS = 2000;
const LOCAL_HOST = /^(127\.0\.0\.1|localhost)(:\d+)?$/i;
// Stremio's apps load their page from web.stremio.com (desktop 5 and the web app) or app.strem.io (older apps);
// native apps and local programs send no Origin.
const STREMIO_ORIGIN = /^https:\/\/([a-z0-9-]+\.)*(stremio\.com|strem\.io)$/i;
const fromStremio = (req) => !req.headers.origin || STREMIO_ORIGIN.test(req.headers.origin);
const VALID_ID = /^tt\d+(:\d+:\d+)?$/; // IMDb id, plus season:episode for series
const FINISHED_KEEP = 50; // finished tests kept in memory (reopening one of them answers at once)

const LOGO = fileURLToPath(new URL('../assets/logo.png', import.meta.url));

const readBody = (req) => new Promise((resolve) => {
  let body = '';
  req.on('data', (d) => { body += d; if (body.length > 10000) req.destroy(); });
  req.on('end', () => resolve(body));
});

export class App {
  constructor({ cfg, log, playback, logFile = null, stateFile = null, ui = null, settingsFile = null, historyFile = null }) {
    Object.assign(this, { cfg, log, playback, logFile, ui });
    this.history = new ShowHistory(historyFile);
    this.line = new LineCapacity(stateFile);
    this.stremio = new StremioServer(cfg.stremioServer, () => !playback.active);
    this.settings = new Settings(settingsFile);
    this.audio = new AudioCheck(this.stremio, this.settings);
    this.sources = new Sources(cfg, () => this.settings.values.sources);
    this.warm = new WarmPool(this.stremio);
    this.speedCache = new SpeedCache(cfg.speedCacheMs);
    this.predictions = new Map();
    this.tests = new Map(); // id -> SpeedTest
  }

  // One title is tested at a time (tests compete for the line). Reopening a title reuses its test unless it is
  // old or was cut short (you opened another title meanwhile, or the streaming server stopped).
  // answerEarly: the list can be refreshed in the Stremio app later, so answer as soon as the sources are known.
  testFor(type, id, answerEarly) {
    let t = this.tests.get(id);
    this.log({ type: 'hit', id, existing: !!t, running: !!t?.running });
    if (!t || Date.now() - t.created > this.cfg.cacheMs || t.incomplete) {
      for (const other of this.tests.values()) other.finish('you opened another title');
      this.warm.dropAll(); // an earlier title's warm download would share the line with this test
      t = new SpeedTest({ type, id, cfg: this.cfg, stremio: this.stremio, sources: this.sources, log: this.log,
        playback: this.playback, warm: this.warm, predictions: this.predictions, speedCache: this.speedCache, line: this.line,
        onUpdate: (test) => this.onTestUpdate(test), audio: this.audio, answerEarly, slowBefore: this.history.wasSlow(id),
        watched: async () => (this.ui ? this.ui.showing(type, id) : null) });
      this.tests.delete(id);
      this.tests.set(id, t);
      // Forget the oldest finished tests (each holds its source list and speed samples).
      const finished = [...this.tests.values()].filter((x) => !x.running);
      for (const old of finished.slice(0, Math.max(0, finished.length - FINISHED_KEEP))) this.tests.delete(old.id);
    }
    return t;
  }

  async streams(type, id) {
    const refreshable = !!(await this.ui?.reachable());
    const t = this.testFor(type, id, refreshable);
    // Stremio is open but its list cannot be refreshed: say so, or the list silently stops updating itself.
    const off = this.ui && !refreshable ? await this.ui.offReason() : null;
    await t.firstAnswer;
    const rows = off ? [refreshOffRow(t), ...presentStreams(t)] : presentStreams(t);
    const top = t.items()[0];
    t.shown = { top: top?.c.hash, measured: MEASURED.has(top?.v.kind), slow: t.slowSources, final: !t.running, at: Date.now(), round: t.round };
    return rows;
  }

  // Stremio shows the list it got and never asks again, so when the list on screen is outdated, reload it in the
  // app: once the test finishes (the list still said "checking"), when a confirmed ✅ pick replaces the ⭐, when the
  // top row gets its first measurement, when the sources turn out to be slow, or when a longer round starts.
  onTestUpdate(t) {
    if (!t.running && !t.recorded && t.wasSlow !== null) { t.recorded = true; this.history.record(t.id, t.wasSlow); }
    this.refreshIfOutdated(t);
  }

  refreshIfOutdated(t) {
    const shown = t.shown;
    if (!this.ui || !shown || shown.refreshing || shown.final || this.playback.active || this.tests.get(t.id) !== t) return;
    const top = t.items()[0];
    if (!t.running && (t.incomplete || STOPPED_FROM_OUTSIDE.has(t.stopReason))) return;
    const gapOk = Date.now() - shown.at >= this.cfg.refreshGapMs;
    const why = !t.running ? 'test finished'
      : top && top.c.hash !== shown.top && top.v.kind === 'safe' && gapOk ? 'better pick'
        : !shown.measured && MEASURED.has(top?.v.kind) && gapOk ? 'first results'
          : t.slowSources && !shown.slow && gapOk ? 'slow sources'
          : t.round > shown.round && gapOk ? 'new round' : null;
    if (!why) return;
    shown.refreshing = true;
    this.ui.refresh(t.type, t.id).then((result) => {
      this.log({ type: 'refresh', id: t.id, why, result });
      // The app did not answer (busy, timed out): try again in a moment, up to 3 times. Another page open:
      // reopening the title asks for a new list anyway.
      if (['refreshed', 'not on a details page', 'showing another title'].includes(result)) return;
      shown.refreshing = false;
      shown.retries = (shown.retries || 0) + 1;
      if (shown.retries <= 3) setTimeout(() => this.refreshIfOutdated(t), REFRESH_RETRY_MS);
    });
  }

  // New settings: earlier lists were ranked with the old ones, so titles are tested again (measured speeds stay
  // cached, so it is quick) and the list open in Stremio is reloaded.
  changeSettings(changes) {
    const values = this.settings.update(changes);
    const last = [...this.tests.values()].at(-1);
    for (const t of this.tests.values()) t.finish('settings changed');
    this.tests.clear();
    this.log({ type: 'settings', values });
    if (last && this.ui) this.ui.refresh(last.type, last.id).then((result) => this.log({ type: 'refresh', id: last.id, why: 'settings changed', result }));
    return values;
  }

  onPlaybackStart() {
    for (const t of this.tests.values()) t.finish('you started playing');
    this.warm.dropAll();
  }

  // Stremio reads the manifest, logo and lists from any origin. The log (what you watch) and the settings are
  // private: no CORS, saving only from FastPick's own page, and only for requests addressed to this PC by name
  // (a website re-pointing its own domain at 127.0.0.1, "DNS rebinding", would otherwise count as same-origin).
  async handle(req, res) {
    const send = (code, body, type = 'application/json', shared = true) => {
      res.writeHead(code, { 'Content-Type': type, ...(shared ? { 'Access-Control-Allow-Origin': '*', 'Access-Control-Allow-Headers': '*' } : { 'X-Frame-Options': 'DENY' }) });
      res.end(typeof body === 'string' ? body : JSON.stringify(body));
    };
    if (!LOCAL_HOST.test(req.headers.host || '')) return send(403, { err: 'forbidden' }, 'application/json', false);
    const url = new URL(req.url, 'http://x');
    if (req.method === 'OPTIONS') return send(204, '');
    if (url.pathname === '/manifest.json') return send(200, { ...MANIFEST, logo: `http://${req.headers.host}/logo.png` });
    if (url.pathname === '/logo.png') { res.writeHead(200, { 'Content-Type': 'image/png', 'Access-Control-Allow-Origin': '*' }); return res.end(fs.readFileSync(LOGO)); }
    if (url.pathname === '/configure') {
      const html = 'text/html; charset=utf-8';
      if (req.method !== 'POST') return send(200, configurePage(this.settings.values), html, false);
      const origin = req.headers.origin;
      if (origin && origin !== `http://${req.headers.host}`) return send(403, 'Settings can only be saved from this page.', 'text/plain; charset=utf-8', false);
      const form = new URLSearchParams(await readBody(req));
      return send(200, configurePage(this.changeSettings(Object.fromEntries(form)), true), html, false);
    }
    if (url.pathname === '/log') return send(200, this.logFile && fs.existsSync(this.logFile) ? fs.readFileSync(this.logFile, 'utf8') : '', 'text/plain; charset=utf-8', false);
    const m = url.pathname.match(/^\/stream\/(movie|series)\/([^/]+)\.json$/);
    if (!m) return send(404, { err: 'not found' });
    const [, type] = m, id = decodeURIComponent(m[2]);
    // A list request starts torrent downloads, so web pages other than Stremio's may not ask for one.
    if (!fromStremio(req)) return send(403, { err: 'only Stremio may ask for lists' });
    if (!VALID_ID.test(id)) return send(404, { err: 'not found' });
    try {
      send(200, { streams: await this.streams(type, id), cacheMaxAge: 0 });
    } catch (e) {
      this.log({ type: 'error', id, err: String(e) });
      send(200, { streams: [] });
    }
  }

  listen(port = this.cfg.port) {
    this.server = http.createServer((req, res) => this.handle(req, res));
    return new Promise((resolve) => this.server.listen(port, '127.0.0.1', () => resolve(this.server.address().port)));
  }

  close() {
    for (const t of this.tests.values()) t.finish('shutting down');
    this.warm.dropAll();
    return new Promise((resolve) => (this.server ? this.server.close(() => resolve()) : resolve()));
  }
}
