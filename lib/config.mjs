// Configuration: built-in defaults < config.json < overrides (tests pass fast timings here).
import fs from 'node:fs';
import path from 'node:path';

export const DEFAULTS = {
  port: 7777,
  stremioServer: 'http://127.0.0.1:11470',
  torrentioUrl: 'https://torrentio.strem.fun',
  cinemetaUrl: 'https://v3-cinemeta.strem.io',
  torrentioConfig: '',
  maxHeight: 1080,
  visibleMbpsAt1080: 8,
  assumeMbps: 8,
  probeBest: 3,
  probeLight: 3,
  minSamples: 3,
  margin: 2.0,
  tickMs: 1000,
  parallelSec: 5,
  parallelMaxSec: 10,
  soloMinSamples: 3,
  soloMaxSamples: 10,
  soloGiveUpRatio: 0.6,
  firstAnswerMs: 15000,
  deadSeconds: 12,
  sessionMaxSec: 150,
  longTestMaxSec: 900, // while the title's page stays open in Stremio, testing goes on in longer rounds up to this
  soloMaxRoundSec: 120, // longest a file is tested alone in one round
  warmSeconds: 90,
  autoRefresh: true, // refresh the list in the Stremio desktop app (Windows; uses its debug port, see README)
  refreshGapMs: 8000, // least time between refreshes of the list in the Stremio app
  cacheMs: 600000,
  speedCacheMs: 600000, // a measured speed is reused this long (the home internet gets busier or quieter)
  checkSeconds: 300,
  scrapeTimeoutMs: 2500,
  // UDP trackers asked for live seeder counts (shown on each row, and "Nobody is seeding" is skipped)
  trackers: [['tracker.opentrackr.org', 1337], ['open.stealth.si', 80], ['tracker.torrent.eu.org', 451],
    ['open.demonii.com', 1337], ['explodie.org', 6969], ['tracker.theoks.net', 6969]],
};

export function loadConfig(dir, overrides = {}) {
  const file = path.join(dir, 'config.json');
  const fromFile = fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, 'utf8')) : {};
  return { ...DEFAULTS, ...fromFile, ...overrides };
}
