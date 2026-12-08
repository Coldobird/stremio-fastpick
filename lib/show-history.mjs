// Which shows had slow sources last time, so the next episode can warn right away. Saved in a small JSON file.
import fs from 'node:fs';

const KEEP_MS = 30 * 24 * 3600 * 1000; // a month: swarms change

export class ShowHistory {
  constructor(file = null) {
    this.file = file;
    this.shows = {};
    try { if (file && fs.existsSync(file)) this.shows = JSON.parse(fs.readFileSync(file, 'utf8')); } catch {}
  }

  // 'tt0200276:4:10' -> 'tt0200276'
  static showOf(id) { return id.split(':')[0]; }

  wasSlow(id) {
    const e = this.shows[ShowHistory.showOf(id)];
    return !!e && e.slow && Date.now() - e.at < KEEP_MS;
  }

  record(id, slow) {
    this.shows[ShowHistory.showOf(id)] = { slow, at: Date.now() };
    for (const [show, e] of Object.entries(this.shows)) if (Date.now() - e.at >= KEEP_MS) delete this.shows[show]; // too old to use
    try { if (this.file) fs.writeFileSync(this.file, JSON.stringify(this.shows)); } catch {}
  }
}
