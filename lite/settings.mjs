// FastPick Lite's settings live in the add-on's address (/<settings>/manifest.json), like other hosted add-ons, so
// the server keeps nothing about you. Unknown values fall back to the defaults.
import { LANGUAGES } from '../lib/languages.mjs';
import { addonBase } from '../lib/sources.mjs';
import { MAX_SOURCES } from '../lib/settings.mjs';

export const DEFAULT_SOURCE = 'https://torrentio.strem.fun';
const DEFAULTS = { speed: 0, lang: '', maxHeight: 1080, sources: [DEFAULT_SOURCE] };
const HEIGHTS = [720, 1080, 2160];

// Sources: any add-ons that list torrents. Only https ones, unless allowHttp (local runs and tests).
export function validSettings(v = {}, allowHttp = false) {
  const sources = (Array.isArray(v.sources) ? v.sources : []).map((s) => addonBase(s, allowHttp)).filter(Boolean).slice(0, MAX_SOURCES);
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
