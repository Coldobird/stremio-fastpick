// Turning the engine's speedometer into a safe estimate.
import fs from 'node:fs';

// Estimate = engine speedometer averaged over the last 3 s. Early on it reads below the sustained speed
// (peers are still being added), so it is a lower bound. Some swarms burst and then choke us
// (seen: 0.9 -> 0.3 MB/s), so when speed is falling use the lowest recent sample.
export function lowerBound(speeds, minSamples = 3) {
  if (speeds.length < minSamples) return null;
  const last3 = speeds.slice(-3);
  const falling = last3[last3.length - 1] < 0.7 * Math.max(...speeds);
  return falling ? Math.min(...last3) : last3.reduce((a, b) => a + b, 0) / last3.length;
}

// One measurement of one file: either "parallel" (sharing the line with other tests) or "solo" (alone).
export class Run {
  constructor() { this.start = Date.now(); this.firstDl = null; this.speeds = []; this.done = false; }

  record(stats) {
    if (this.firstDl === null && stats?.downloadSpeed > 0) this.firstDl = Date.now();
    if (this.firstDl !== null) this.speeds.push(stats?.downloadSpeed || 0);
  }

  silentFor(ms) { return this.firstDl === null && Date.now() - this.start > ms; }
}

// The most this internet line has delivered (all tests together). Remembered across tests and restarts, so a file
// that needs more than the line can ever give is not worth a solo test. 0 = not known yet.
export class LineCapacity {
  constructor(file = null) {
    this.file = file;
    this.cap = 0;
    try { if (file) this.cap = JSON.parse(fs.readFileSync(file, 'utf8')).lineCap || 0; } catch {}
  }

  observe(bytesPerSec) {
    if (bytesPerSec <= this.cap * 1.05) return;
    this.cap = bytesPerSec;
    try { if (this.file) fs.writeFileSync(this.file, JSON.stringify({ lineCap: Math.round(this.cap) })); } catch {}
  }

  // Can a file needing `need` bytes/s (with margin) be confirmed on this line? Unknown capacity: assume yes.
  canReach(need) { return !this.cap || need <= this.cap * 1.1; }
}

// Solo results of recently tested torrents, so reopening a title (or a season pack shared by
// several episodes) can answer instantly.
export class SpeedCache {
  constructor(ttlMs) { this.ttlMs = ttlMs; this.entries = new Map(); } // hash -> { lb, alone, at }

  get(hash) {
    const e = this.entries.get(hash);
    if (!e) return null;
    if (Date.now() - e.at > this.ttlMs) { this.entries.delete(hash); return null; }
    return e;
  }

  // A speed measured while sharing the line is a floor, so it is final only when it was already fast enough.
  set(hash, lb, alone) { this.entries.set(hash, { lb, alone, at: Date.now() }); }
}
