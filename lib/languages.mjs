// Audio languages: how Torrentio hints at them in titles (flags, words) and how files tag their audio tracks.
export const LANGUAGES = {
  pt: { name: 'Português', short: 'PT', flags: ['🇵🇹', '🇧🇷'], tags: ['por', 'pt', 'pob', 'pt-br'], words: /\b(dublad[oa]s?|dublagem|pt[-. ]?br|portugu[eê]s|portuguese|brazilian)\b/i },
  en: { name: 'English', short: 'EN', flags: ['🇬🇧', '🇺🇸'], tags: ['eng', 'en'], words: /\b(english|dual[ .-]?audio|multi)\b/i },
  es: { name: 'Español', short: 'ES', flags: ['🇪🇸', '🇲🇽'], tags: ['spa', 'es', 'es-419'], words: /\b(latino|castellano|spanish|español|espanol)\b/i },
  fr: { name: 'Français', short: 'FR', flags: ['🇫🇷'], tags: ['fre', 'fra', 'fr'], words: /\b(french|truefrench|vff|vf2?)\b/i },
  de: { name: 'Deutsch', short: 'DE', flags: ['🇩🇪'], tags: ['ger', 'deu', 'de'], words: /\b(german|deutsch)\b/i },
  it: { name: 'Italiano', short: 'IT', flags: ['🇮🇹'], tags: ['ita', 'it'], words: /\b(italian|italiano)\b/i },
  ja: { name: '日本語', short: 'JA', flags: ['🇯🇵'], tags: ['jpn', 'ja'], words: /\bjapanese\b/i },
  ru: { name: 'Русский', short: 'RU', flags: ['🇷🇺'], tags: ['rus', 'ru'], words: /\b(russian|rus)\b/i },
};

const ANY_FLAG = /[\u{1F1E6}-\u{1F1FF}]{2}/u;

// "Legendado" (Portuguese subtitles) with no dub: the 🇧🇷 flag is about the subtitles, the audio is the original.
const SUBTITLED_ONLY = /\blegendad[oa]s?\b/i;
const DUBBED_PT = /\b(dublad[oa]s?|dublagem|dual[ .-]?audio|nacional)\b/i;

// Languages a Torrentio title hints at. Titles with no flag and no language word are usually English-only, and so
// is the original audio of a Portuguese-subtitled release.
export function titleLanguages(title) {
  const found = new Set(Object.entries(LANGUAGES).filter(([, l]) => l.flags.some((f) => title.includes(f)) || l.words.test(title)).map(([k]) => k));
  if (SUBTITLED_ONLY.test(title) && !DUBBED_PT.test(title)) { found.delete('pt'); found.add('en'); }
  if (!ANY_FLAG.test(title) && !found.size) found.add('en');
  return found;
}

// Languages of a file's audio tracks as probed, e.g. [{ language: 'por', title: 'Dublado' }] -> Set {'pt'}.
// A track without a language tag counts only if its title names the language.
export function trackLanguages(tracks) {
  const found = new Set();
  for (const t of tracks) {
    const tag = (t.language || '').toLowerCase();
    for (const [k, l] of Object.entries(LANGUAGES)) if (l.tags.includes(tag) || (t.title && l.words.test(t.title))) found.add(k);
  }
  return found;
}
