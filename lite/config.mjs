// FastPick Lite's settings that are not per-user (per-user ones come from its install link, see settings.mjs).
export const DEFAULTS = {
  torrentioUrl: 'https://torrentio.strem.fun',
  cinemetaUrl: 'https://v3-cinemeta.strem.io',
  torrentioConfig: '',
  maxHeight: 1080,
  visibleMbpsAt1080: 8,
  assumeMbps: 8,
  scrapeTimeoutMs: 2500,
  // UDP trackers asked for live seeder counts
  trackers: [['tracker.opentrackr.org', 1337], ['open.stealth.si', 80], ['tracker.torrent.eu.org', 451],
    ['open.demonii.com', 1337], ['explodie.org', 6969], ['tracker.theoks.net', 6969]],
};
