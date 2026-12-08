// Audio-language check for the language chosen in the settings. Torrentio's title gives a hint for every source;
// files FastPick downloads anyway (while speed-testing) are probed through Stremio's server for their real tracks.
import { LANGUAGES, titleLanguages, trackLanguages } from './languages.mjs';

const MAX_PROBES = 2; // at once; each makes Stremio's ffprobe read the file's header
// Per file, not per torrent: episodes of a season pack can have different audio.
const fileKey = (c) => `${c.hash}/${c.idx}`;
const BONUS = 1e4; // quality-score bonus that puts every source with the language above all without it

export class AudioCheck {
  constructor(stremio, settings) {
    Object.assign(this, { stremio, settings, tracks: new Map(), pending: new Set() }); // file key -> Set of languages
  }

  get lang() { return this.settings.values.audioLang; }
  get mode() { return this.settings.values.audioMode; }
  get short() { return LANGUAGES[this.lang]?.short; }
  // Whether the language changes the ranking (not just the labels).
  get ranks() { return !!this.lang && this.mode !== 'mark'; }
  probing(c) { return this.pending.has(fileKey(c)); }

  // 'yes' (probed), 'no' (probed: other languages only), 'likely' (title hint), 'unknown'; null when no language is set.
  status(c) {
    if (!this.lang) return null;
    const probed = this.tracks.get(fileKey(c));
    if (probed?.size) return probed.has(this.lang) ? 'yes' : 'no';
    return titleLanguages(c.raw.title).has(this.lang) ? 'likely' : 'unknown';
  }

  // Added to the quality score: "prefer"/"only" rank sources with the language first, and drop ones proven without it.
  bonus(c) {
    const s = this.status(c);
    if (!s || this.mode === 'mark') return 0;
    return s === 'yes' || s === 'likely' ? BONUS : s === 'no' ? -BONUS : 0;
  }

  // "only": the sources that have (or probably have) the language, or all of them when none does.
  filter(cands) {
    if (this.mode !== 'only' || !this.lang) return cands;
    const ok = cands.filter((c) => ['yes', 'likely'].includes(this.status(c)));
    return ok.length ? ok : cands;
  }

  // Probes a file whose torrent is downloading right now (never revives a removed one; see StremioServer).
  probe(c) {
    const key = fileKey(c);
    if (!this.lang || this.tracks.has(key) || this.pending.has(key) || this.pending.size >= MAX_PROBES) return;
    this.pending.add(key);
    this.stremio.probeAudio(c.hash, c.idx)
      .then((tracks) => { if (tracks) this.tracks.set(key, trackLanguages(tracks)); })
      .finally(() => this.pending.delete(key));
  }
}
