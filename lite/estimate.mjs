// FastPick Lite cannot test downloads (it runs on a server, not on your PC), so it estimates: does the speed the file
// needs fit your internet speed, and are enough people sharing it right now?
const OVERHEAD = 0.8; // part of your internet speed a torrent can really use
const MANY = 10; // people sharing: enough for a steady speed
const SOME = 3;

export const KIND_ORDER = { good: 0, maybe: 1, unknown: 2, slow: 3, nopeers: 4, wrongfile: 5 };

// c: a parsed source (required = bytes/s it needs, seeders, live); userBps: your speed in bytes/s, or 0 when unknown.
export function estimate(c, userBps) {
  const seeders = c.live?.s ?? c.seeders;
  if (c.wrongFile) return { kind: 'wrongfile', seeders };
  if (!seeders) return { kind: 'nopeers', seeders };
  if (!userBps) return { kind: seeders >= MANY ? 'unknown' : 'slow', seeders, fewPeers: seeders < MANY };
  const ratio = (userBps * OVERHEAD) / c.required;
  if (ratio >= 2 && seeders >= MANY) return { kind: 'good', seeders, ratio };
  if (ratio >= 1.2 && seeders >= SOME) return { kind: 'maybe', seeders, ratio };
  return { kind: 'slow', seeders, ratio, fewPeers: ratio >= 1.2 };
}
