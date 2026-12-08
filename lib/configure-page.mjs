// The settings page Stremio opens from FastPick's "Configure" button (a plain form; a tiny script updates the example).
import { LANGUAGES } from './languages.mjs';
import { AUDIO_MODES, MAX_SOURCES } from './settings.mjs';

const esc = (s) => String(s).replace(/[&<>"]/g, (ch) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[ch]);
const option = (value, label, current, short = '') => `<option value="${esc(value)}" data-short="${esc(short)}"${value === current ? ' selected' : ''}>${esc(label)}</option>`;

const hint = (s) => s ? `🗣️${s} = has it · 🗣️${s}? = the title says so · 🔇${s} = checked, it doesn't` : 'Sources are not checked for audio.';

export function configurePage(values, saved = false) {
  const langs = [option('', "Don't check", values.audioLang), ...Object.entries(LANGUAGES).map(([k, l]) => option(k, l.name, values.audioLang, l.short))];
  const modes = Object.entries(AUDIO_MODES).map(([k, label]) => `
        <label class="mode"><input type="radio" name="audioMode" value="${k}"${k === values.audioMode ? ' checked' : ''}> ${esc(label)}</label>`).join('');
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>FastPick settings</title>
<style>
  :root { --bg: #0f0d1a; --card: #1b1830; --text: #ece9f7; --muted: #a49fbd; --accent: #7b5bf5; --ok: #3fb950; --line: #2e2a4a; }
  * { box-sizing: border-box; }
  body { margin: 0; background: var(--bg); color: var(--text); font: 16px/1.5 system-ui, -apple-system, "Segoe UI", sans-serif; }
  main { max-width: 480px; margin: 0 auto; padding: 32px 16px; }
  h1 { font-size: 1.375rem; margin: 0 0 4px; }
  .sub { color: var(--muted); margin: 0 0 24px; font-size: 0.875rem; }
  form { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 20px; }
  fieldset { border: 0; margin: 0 0 20px; padding: 0; }
  legend, .label { font-weight: 600; margin-bottom: 8px; padding: 0; }
  .hint { color: var(--muted); font-size: 0.8125rem; margin: 6px 0 0; }
  select, textarea { width: 100%; padding: 10px 12px; border-radius: 8px; border: 1px solid var(--line); background: var(--bg); color: var(--text); font: inherit; }
  .mode { display: flex; gap: 10px; align-items: center; padding: 8px 0; cursor: pointer; }
  input[type=radio] { accent-color: var(--accent); width: 18px; height: 18px; margin: 0; }
  button { width: 100%; padding: 12px; border: 0; border-radius: 8px; background: var(--accent); color: #fff; font: inherit; font-weight: 600; cursor: pointer; }
  textarea { resize: vertical; }
  select:focus-visible, textarea:focus-visible, input:focus-visible, button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  .saved { color: var(--ok); margin: 16px 0 0; text-align: center; }
</style>
</head>
<body>
<main>
  <h1>FastPick settings</h1>
  <p class="sub">Changes apply to the next title you open.</p>
  <form method="post" action="/configure">
    <fieldset>
      <label class="label" for="audioLang">Audio language</label>
      <select id="audioLang" name="audioLang">${langs.join('')}</select>
      <p class="hint" id="hint">${esc(hint(LANGUAGES[values.audioLang]?.short))}</p>
    </fieldset>
    <fieldset>
      <legend>Sources with that audio</legend>${modes}
    </fieldset>
    <fieldset>
      <label class="label" for="sources">Torrent add-ons</label>
      <textarea id="sources" name="sources" rows="3" spellcheck="false" placeholder="Empty: Torrentio">${esc(values.sources.join('\n'))}</textarea>
      <p class="hint">One link per line, up to ${MAX_SOURCES}. Paste an add-on's install link (Torrentio, MediaFusion…) to keep its settings.</p>
    </fieldset>
    <button type="submit">Save</button>
    ${saved ? '<p class="saved" role="status">Saved. You can go back to Stremio.</p>' : ''}
  </form>
</main>
<script>
  const sel = document.getElementById('audioLang'), out = document.getElementById('hint'), hint = ${hint.toString()};
  sel.addEventListener('change', () => { out.textContent = hint(sel.selectedOptions[0].dataset.short); });
</script>
</body>
</html>`;
}
