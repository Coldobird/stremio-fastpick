// Settings changed from the add-on's Configure page in Stremio, saved in settings.json.
import fs from 'node:fs';
import { LANGUAGES } from './languages.mjs';

export const AUDIO_MODES = {
  mark: 'Just show which ones have it',
  prefer: 'Put them first',
  only: 'Show only those',
};
const DEFAULTS = { audioLang: '', audioMode: 'prefer' };

export class Settings {
  constructor(file = null) {
    this.file = file;
    let saved = {};
    try { if (file && fs.existsSync(file)) saved = JSON.parse(fs.readFileSync(file, 'utf8')); } catch {}
    this.values = this.valid({ ...DEFAULTS, ...saved });
  }

  // Unknown values fall back to the defaults.
  valid(v) {
    return {
      audioLang: v.audioLang in LANGUAGES ? v.audioLang : '',
      audioMode: v.audioMode in AUDIO_MODES ? v.audioMode : DEFAULTS.audioMode,
    };
  }

  update(changes) {
    this.values = this.valid({ ...this.values, ...changes });
    if (this.file) fs.writeFileSync(this.file, JSON.stringify(this.values, null, 2));
    return this.values;
  }
}
