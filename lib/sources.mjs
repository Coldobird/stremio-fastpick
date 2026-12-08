// Where candidates come from: Torrentio (streams), Cinemeta (runtime), UDP trackers (live seeders).
import { liveSeeders } from './scrape.mjs';

export class Sources {
  constructor(cfg) { this.cfg = cfg; }

  async streams(type, id) {
    const prefix = this.cfg.torrentioConfig ? `/${this.cfg.torrentioConfig}` : '';
    const r = await fetch(`${this.cfg.torrentioUrl}${prefix}/stream/${type}/${id}.json`, { signal: AbortSignal.timeout(15000) });
    if (!r.ok) throw new Error(`Torrentio answered ${r.status}`);
    return (await r.json()).streams || [];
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
