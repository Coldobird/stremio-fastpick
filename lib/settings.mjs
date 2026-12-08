// Settings changed from the add-on's Configure page in Stremio, saved in settings.json.
import fs from 'node:fs';
import { LANGUAGES } from './languages.mjs';
import { addonBase } from './sources.mjs';

export const AUDIO_MODES = {
  mark: 'Just show which ones have it',
  prefer: 'Put them first',
  only: 'Show only those',
};
// sources: torrent add-ons to read (empty: Torrentio)
const DEFAULTS = { audioLang: '', audioMode: 'prefer', sources: [] };
export const MAX_SOURCES = 5;

export class Settings {
  constructor(file = null) {
    this.file = file;
    let saved = {};
    try { if (file && fs.existsSync(file)) saved = JSON.parse(fs.readFileSync(file, 'utf8')); } catch {}
    this.values = this.valid({ ...DEFAULTS, ...saved });
  }

  // Unknown values fall back to the defaults. Sources come as a list, or as the page's text (one link per line).
  valid(v) {
    const links = Array.isArray(v.sources) ? v.sources : String(v.sources ?? '').split(/\s+/);
    return {
      audioLang: v.audioLang in LANGUAGES ? v.audioLang : '',
      audioMode: v.audioMode in AUDIO_MODES ? v.audioMode : DEFAULTS.audioMode,
      sources: [...new Set(links.map((l) => addonBase(l, true)).filter(Boolean))].slice(0, MAX_SOURCES),
    };
  }

  update(changes) {
    this.values = this.valid({ ...this.values, ...changes });
    if (this.file) fs.writeFileSync(this.file, JSON.stringify(this.values, null, 2));
    return this.values;
  }
}
