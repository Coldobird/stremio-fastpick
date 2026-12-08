// FastPick Lite's settings live in the add-on's address (/<settings>/manifest.json), like other hosted add-ons, so
// the server keeps nothing about you. Unknown values fall back to the defaults.
import { LANGUAGES } from '../lib/languages.mjs';

export const DEFAULT_SOURCE = 'https://torrentio.strem.fun';
const DEFAULTS = { speed: 0, lang: '', maxHeight: 1080, sources: [DEFAULT_SOURCE] };
const HEIGHTS = [720, 1080, 2160];

// A source is any add-on that lists torrents; a pasted ".../manifest.json" link (with its own settings) works too.
// Only https add-ons, unless allowHttp (add-ons on this machine, for local runs and tests).
const sourceBase = (url, allowHttp) => {
  try {
    const u = new URL(String(url).trim().replace(/\/manifest\.json$/, '').replace(/\/+$/, ''));
    return u.protocol === 'https:' || (allowHttp && u.protocol === 'http:') ? u.href.replace(/\/+$/, '') : null;
  } catch { return null; }
};

export function validSettings(v = {}, allowHttp = false) {
  const sources = (Array.isArray(v.sources) ? v.sources : []).map((s) => sourceBase(s, allowHttp)).filter(Boolean).slice(0, 5);
  return {
    speed: Number(v.speed) > 0 && Number(v.speed) <= 10000 ? Math.round(Number(v.speed)) : DEFAULTS.speed, // Mbps
    lang: v.lang in LANGUAGES ? v.lang : DEFAULTS.lang,
    maxHeight: HEIGHTS.includes(Number(v.maxHeight)) ? Number(v.maxHeight) : DEFAULTS.maxHeight,
    sources: sources.length ? [...new Set(sources)] : DEFAULTS.sources,
  };
}

export const encodeSettings = (v) => Buffer.from(JSON.stringify(v)).toString('base64url');

export function decodeSettings(text, allowHttp = false) {
  try { return validSettings(JSON.parse(Buffer.from(text, 'base64url').toString('utf8')), allowHttp); } catch { return null; }
}
