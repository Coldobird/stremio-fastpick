// FastPick Lite's Configure page: the choices are put in the add-on's address, then Stremio installs that address.
import { LANGUAGES } from '../lib/languages.mjs';

const esc = (s) => String(s).replace(/[&<>"]/g, (ch) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[ch]);
const option = (value, label, current) => `<option value="${esc(value)}"${String(value) === String(current) ? ' selected' : ''}>${esc(label)}</option>`;

// base: this server's address (https://...); values: the current settings; fullUrl: the FastPick app's page.
export function liteConfigurePage(base, values, fullUrl) {
  const langs = [option('', "Don't check", values.lang), ...Object.entries(LANGUAGES).map(([k, l]) => option(k, l.name, values.lang))];
  const heights = [[720, '720p'], [1080, '1080p (Full HD)'], [2160, '4K']].map(([h, label]) => option(h, label, values.maxHeight));
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>FastPick Lite settings</title>
<style>
  :root { --bg: #0f0d1a; --card: #1b1830; --text: #ece9f7; --muted: #a49fbd; --accent: #7b5bf5; --line: #2e2a4a; }
  * { box-sizing: border-box; }
  body { margin: 0; background: var(--bg); color: var(--text); font: 16px/1.5 system-ui, -apple-system, "Segoe UI", sans-serif; }
  main { max-width: 480px; margin: 0 auto; padding: 32px 16px; }
  h1 { font-size: 1.375rem; margin: 0 0 4px; }
  .sub { color: var(--muted); margin: 0 0 24px; font-size: 0.875rem; }
  form { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 20px; }
  .field { margin: 0 0 20px; }
  label { display: block; font-weight: 600; margin-bottom: 8px; }
  .hint { color: var(--muted); font-size: 0.8125rem; margin: 6px 0 0; }
  input, select, textarea { width: 100%; padding: 10px 12px; border-radius: 8px; border: 1px solid var(--line); background: var(--bg); color: var(--text); font: inherit; }
  textarea { min-height: 72px; resize: vertical; }
  .row { display: flex; gap: 8px; }
  .row input { flex: 1; }
  button, .install { display: block; width: 100%; padding: 12px; border: 0; border-radius: 8px; background: var(--accent); color: #fff; font: inherit; font-weight: 600; cursor: pointer; text-align: center; text-decoration: none; }
  .row button { width: auto; padding: 10px 14px; background: var(--line); }
  input:focus-visible, select:focus-visible, textarea:focus-visible, button:focus-visible, a:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  .copy { color: var(--muted); font-size: 0.8125rem; margin: 12px 0 0; text-align: center; word-break: break-all; }
  a { color: var(--text); }
</style>
</head>
<body>
<main>
  <h1>FastPick Lite</h1>
  <p class="sub">Puts first the best quality that should fit your internet speed. For real speed tests on your PC, see <a href="${esc(fullUrl)}">FastPick</a>.</p>
  <form id="form">
    <div class="field">
      <label for="speed">Your internet speed (Mbps)</label>
      <div class="row"><input id="speed" type="number" min="1" max="10000" inputmode="numeric" value="${values.speed || ''}" placeholder="for example 50"><button type="button" id="measure">Measure</button></div>
      <p class="hint" id="measureHint">Measure checks your download speed for a few seconds.</p>
    </div>
    <div class="field">
      <label for="maxHeight">Your screen</label>
      <select id="maxHeight">${heights.join('')}</select>
    </div>
    <div class="field">
      <label for="lang">Audio language</label>
      <select id="lang">${langs.join('')}</select>
      <p class="hint">Sources whose title shows it go first.</p>
    </div>
    <div class="field">
      <label for="sources">Torrent add-ons to use (one link per line)</label>
      <textarea id="sources" spellcheck="false">${esc(values.sources.join('\n'))}</textarea>
      <p class="hint">Paste your own Torrentio (or other torrent add-on) link to keep its settings.</p>
    </div>
    <a class="install" id="install" href="#">Install in Stremio</a>
    <p class="copy" id="copy"></p>
  </form>
</main>
<script>
  const base = ${JSON.stringify(base)};
  const $ = (id) => document.getElementById(id);
  const settings = () => ({ speed: Number($('speed').value) || 0, maxHeight: Number($('maxHeight').value), lang: $('lang').value,
    sources: $('sources').value.split(/\\s+/).filter(Boolean) });
  const encode = (v) => btoa(unescape(encodeURIComponent(JSON.stringify(v)))).replace(/\\+/g, '-').replace(/\\//g, '_').replace(/=+$/, '');
  const update = () => {
    const url = base + '/' + encode(settings()) + '/manifest.json';
    $('install').href = url.replace(/^https?:/, 'stremio:');
    $('copy').textContent = 'Or paste this link in Stremio: ' + url;
  };
  $('form').addEventListener('input', update);
  $('measure').addEventListener('click', async () => {
    const hint = $('measureHint');
    hint.textContent = 'Measuring…';
    try {
      const t0 = performance.now(), bytes = 25e6;
      const r = await fetch('https://speed.cloudflare.com/__down?bytes=' + bytes, { cache: 'no-store' });
      await r.arrayBuffer();
      const mbps = Math.round((bytes * 8) / ((performance.now() - t0) / 1000) / 1e6);
      $('speed').value = mbps;
      hint.textContent = 'Measured ' + mbps + ' Mbps on this device. Use the speed of the device you watch on.';
      update();
    } catch { hint.textContent = 'Could not measure. Type your speed instead.'; }
  });
  update();
</script>
</body>
</html>`;
}
