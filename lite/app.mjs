// FastPick Lite: a hosted add-on (no app on your PC). It gathers the sources of your torrent add-ons and sorts them
// by how likely they are to play smoothly on your internet speed. Tests build it with fake add-on URLs.
import http from 'node:http';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { parseCandidate, qualityScore, looksLikeWrongFile } from '../lib/quality.mjs';
import { Sources } from '../lib/sources.mjs';
import { LANGUAGES, titleLanguages } from '../lib/languages.mjs';
import { estimate, KIND_ORDER } from './estimate.mjs';
import { validSettings, decodeSettings } from './settings.mjs';
import { liteConfigurePage } from './configure-page.mjs';

const VERSION = JSON.parse(fs.readFileSync(new URL('../package.json', import.meta.url), 'utf8')).version;
const FULL_URL = 'https://github.com/Coldobird/stremio-fastpick';
export const MANIFEST = {
  id: 'community.fastpick.lite', version: VERSION, name: 'FastPick Lite',
  description: `Sorts torrent sources by how likely they are to play smoothly on your internet speed (set in Configure). For real speed tests on your PC, see FastPick: ${FULL_URL}`,
  resources: ['stream'], types: ['movie', 'series'], idPrefixes: ['tt'], catalogs: [],
  behaviorHints: { configurable: true, configurationRequired: false },
};
const VALID_ID = /^tt\d+(:\d+:\d+)?$/;
const LOGO = fileURLToPath(new URL('../assets/logo.png', import.meta.url));
const CACHE_MS = 10 * 60 * 1000; // one title's sources and live seeders are reused this long
const CACHE_MAX = 500;
const mb = (b) => (b / 1048576).toFixed(b >= 10485760 ? 0 : 1);

export class LiteApp {
  // cfg: lib/config.mjs settings (Cinemeta, trackers, quality); log(o) for errors; allowHttpSources: also accept
  // http add-on links (local runs and tests; the hosted add-on only reads https ones).
  constructor({ cfg, log, allowHttpSources = false }) {
    Object.assign(this, { cfg, log, allowHttpSources, cache: new Map() });
    this.meta = new Sources(cfg);
  }

  // Every source of every add-on (deduplicated), the runtime and live seeders, for one title. Cached a while.
  async title(type, id, addons) {
    const key = `${addons.join(' ')}|${type}|${id}`;
    const hit = this.cache.get(key);
    if (hit && Date.now() - hit.at < CACHE_MS) return hit.value;
    const [lists, runtime] = await Promise.all([
      Promise.all(addons.map((a) => this.addonStreams(a, type, id))),
      this.meta.runtimeSec(type, id),
    ]);
    const seen = new Set();
    const streams = lists.flat().filter((s) => {
      const k = `${s.infoHash?.toLowerCase()}/${s.fileIdx ?? 0}`;
      if (!s.infoHash || seen.has(k)) return false;
      seen.add(k);
      return true;
    });
    const live = await this.meta.liveSeeders([...new Set(streams.map((s) => s.infoHash.toLowerCase()))]).catch(() => ({}));
    const value = { streams, live, runtime: runtime || (type === 'movie' ? 110 * 60 : 45 * 60) };
    this.cache.delete(key);
    this.cache.set(key, value);
    if (this.cache.size > CACHE_MAX) this.cache.delete(this.cache.keys().next().value);
    return value;
  }

  // One add-on's list; an add-on that fails or is slow is left out.
  async addonStreams(base, type, id) {
    try {
      const r = await fetch(`${base}/stream/${type}/${encodeURIComponent(id)}.json`, { signal: AbortSignal.timeout(10000) });
      if (!r.ok) throw new Error(`answered ${r.status}`);
      return (await r.json()).streams || [];
    } catch (e) {
      this.log({ type: 'error', source: base, id, err: String(e) });
      return [];
    }
  }

  async streams(type, id, settings) {
    const { streams, live, runtime } = await this.title(type, id, settings.sources);
    const userBps = (settings.speed * 1e6) / 8;
    const quality = { ...this.cfg, maxHeight: settings.maxHeight };
    const items = streams.map((s) => {
      const c = parseCandidate({ ...s, title: s.title ?? s.description ?? '' });
      c.size ??= s.behaviorHints?.videoSize || null;
      c.live = live[c.hash];
      c.required = c.size ? c.size / runtime : (this.cfg.assumeMbps * 1e6) / 8;
      c.wrongFile = looksLikeWrongFile(c, runtime);
      c.hasLang = !!settings.lang && titleLanguages(c.raw.title ?? c.raw.description ?? '').has(settings.lang);
      c.q = qualityScore(c, quality) + (c.hasLang ? 1e4 : 0);
      return { c, e: estimate(c, userBps) };
    }).filter(({ c }) => !settings.maxHeight || c.res <= settings.maxHeight);
    items.sort((a, b) => KIND_ORDER[a.e.kind] - KIND_ORDER[b.e.kind]
      || (a.e.kind === 'slow' ? (b.e.ratio ?? 0) - (a.e.ratio ?? 0) : 0) || b.c.q - a.c.q);
    return items.map(({ c, e }, i) => this.row(c, e, i === 0 && ['good', 'maybe', 'unknown'].includes(e.kind), settings));
  }

  row(c, e, starred, settings) {
    const dot = { good: ' 🟢', maybe: ' 🟡', slow: ' 🔴' }[e.kind] || '';
    const lang = c.hasLang ? ` 🗣️${LANGUAGES[settings.lang].short}?` : '';
    const verdict = {
      good: '🟢 Should play smoothly',
      maybe: '🟡 Might pause',
      slow: e.fewPeers ? '🔴 Few people sharing it' : '🔴 Too big for your connection',
      unknown: '⚪ Set your internet speed in Configure',
      nopeers: '❌ Nobody is sharing it right now',
      wrongfile: '⚠️ Probably not this video (a sample/extra, or the file is far too small)',
    }[e.kind];
    const numbers = [`needs ${mb(c.required)} MB/s${settings.speed ? ` · you have ${mb((settings.speed * 1e6) / 8)}` : ''}`];
    if (c.sizeText || c.size) numbers.push(`💾 ${c.sizeText || `${(c.size / 1073741824).toFixed(1)} GB`}`);
    numbers.push(`👤 ${e.seeders ?? 0}`);
    return {
      ...c.raw,
      name: `FastPick Lite${starred ? ' ⭐' : ''}\n${c.res ? `${c.res}p` : '?'}${dot}${lang}`,
      title: `${verdict}\n${c.firstLine}\n${numbers.join(' · ')}`,
      description: undefined,
    };
  }

  // Routes: /manifest.json, /configure and /stream/... with or without the settings segment in front.
  async handle(req, res) {
    const send = (code, body, type = 'application/json') => {
      res.writeHead(code, { 'Content-Type': type, 'Access-Control-Allow-Origin': '*', 'Access-Control-Allow-Headers': '*' });
      res.end(typeof body === 'string' || Buffer.isBuffer(body) ? body : JSON.stringify(body));
    };
    if (req.method === 'OPTIONS') return send(204, '');
    const base = `${req.headers['x-forwarded-proto']?.split(',')[0] || 'http'}://${req.headers.host}`;
    const parts = new URL(req.url, 'http://x').pathname.split('/').filter(Boolean);
    const settings = parts.length > 1 && parts[0] !== 'stream' ? decodeSettings(parts.shift(), this.allowHttpSources) : validSettings();
    if (!settings) return send(404, { err: 'not found' });
    const path = parts.join('/');
    if (path === '' || path === 'configure') return send(200, liteConfigurePage(base, settings, FULL_URL), 'text/html; charset=utf-8');
    if (path === 'manifest.json') return send(200, { ...MANIFEST, logo: `${base}/logo.png` });
    if (path === 'logo.png') return send(200, fs.readFileSync(LOGO), 'image/png');
    const m = path.match(/^stream\/(movie|series)\/([^/]+)\.json$/);
    const id = m && decodeURIComponent(m[2]);
    if (!m || !VALID_ID.test(id)) return send(404, { err: 'not found' });
    try {
      send(200, { streams: await this.streams(m[1], id, settings), cacheMaxAge: 600 });
    } catch (e) {
      this.log({ type: 'error', id, err: String(e) });
      send(200, { streams: [] });
    }
  }

  listen(port) {
    this.server = http.createServer((req, res) => this.handle(req, res));
    return new Promise((resolve) => this.server.listen(port, () => resolve(this.server.address().port)));
  }

  close() { return new Promise((resolve) => (this.server ? this.server.close(() => resolve()) : resolve())); }
}
