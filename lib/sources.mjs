// Where candidates come from: torrent add-ons (streams; Torrentio unless others are chosen), Cinemeta (runtime),
// UDP trackers (live seeders).
import { liveSeeders } from './scrape.mjs';

// An add-on's base address from a link to it: a pasted ".../manifest.json" link (with the add-on's own settings)
// works. null for anything else; http only if allowHttp.
export function addonBase(url, allowHttp) {
  try {
    const u = new URL(String(url).trim().replace(/\/manifest\.json$/, '').replace(/\/+$/, ''));
    return u.protocol === 'https:' || (allowHttp && u.protocol === 'http:') ? u.href.replace(/\/+$/, '') : null;
  } catch { return null; }
}

export class Sources {
  // addons(): the add-on base addresses to ask for streams (empty: Torrentio with cfg.torrentioConfig).
  constructor(cfg, addons = () => []) { Object.assign(this, { cfg, addons }); }

  // Every add-on's streams, without duplicates (same torrent and file). An add-on that fails is left out; if all
  // fail, the error goes up.
  async streams(type, id) {
    const torrentio = `${this.cfg.torrentioUrl}${this.cfg.torrentioConfig ? `/${this.cfg.torrentioConfig}` : ''}`;
    const bases = this.addons().length ? this.addons() : [torrentio];
    const lists = await Promise.allSettled(bases.map(async (base) => {
      const r = await fetch(`${base}/stream/${type}/${encodeURIComponent(id)}.json`, { signal: AbortSignal.timeout(15000) });
      if (!r.ok) throw new Error(`${new URL(base).host} answered ${r.status}`);
      return (await r.json()).streams || [];
    }));
    const ok = lists.filter((l) => l.status === 'fulfilled');
    if (!ok.length) throw lists[0].reason;
    const seen = new Set();
    return ok.flatMap((l) => l.value).filter((s) => {
      const k = `${String(s.infoHash).toLowerCase()}/${s.fileIdx ?? 0}`;
      if (!s.infoHash) return true; // streams without a torrent pass through untouched
      if (seen.has(k)) return false;
      seen.add(k);
      return true;
    });
  }

  // Cinemeta's runtime, or null when missing or implausible (it lists The West Wing as "1 min", which made every
  // episode look like it needed 44x its real speed).
  async runtimeSec(type, id) {
    try {
      const m = await fetch(`${this.cfg.cinemetaUrl}/meta/${type}/${id.split(':')[0]}.json`, { signal: AbortSignal.timeout(5000) }).then((r) => r.json());
      const min = Number(String(m.meta?.runtime || '').match(/\d+/)?.[0] || 0);
      const [lo, hi] = type === 'movie' ? [40, 300] : [15, 180];
      return min >= lo && min <= hi ? min * 60 : null;
    } catch { return null; }
  }

  liveSeeders(hashes) {
    return this.cfg.trackers.length ? liveSeeders(hashes, this.cfg.trackers, this.cfg.scrapeTimeoutMs) : Promise.resolve({});
  }
}
