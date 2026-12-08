package fastpick

import (
	"fmt"
	"html"
	"strings"
)

// The settings page Stremio opens from FastPick's "Configure" button (a plain form; a tiny script updates the hint).

func option(value, label, current, short string) string {
	sel := ""
	if value == current {
		sel = " selected"
	}
	return fmt.Sprintf(`<option value="%s" data-short="%s"%s>%s</option>`, html.EscapeString(value), html.EscapeString(short), sel, html.EscapeString(label))
}

func audioHint(short string) string {
	if short == "" {
		return "Sources are not checked for audio."
	}
	return fmt.Sprintf("🗣️%[1]s = has it · 🗣️%[1]s? = the title says so · 🔇%[1]s = checked, it doesn't", short)
}

// hintScript is audioHint for the page's script.
const hintScript = "(s) => s ? `🗣️${s} = has it · 🗣️${s}? = the title says so · 🔇${s} = checked, it doesn't` : 'Sources are not checked for audio.'"

func ConfigurePage(v SettingsValues, saved bool) string {
	langs := []string{option("", "Don't check", v.AudioLang, "")}
	short := ""
	for _, l := range Languages {
		langs = append(langs, option(l.Code, l.Name, v.AudioLang, l.Short))
		if l.Code == v.AudioLang {
			short = l.Short
		}
	}
	var modes strings.Builder
	for _, m := range AudioModes {
		checked := ""
		if m.Key == v.AudioMode {
			checked = " checked"
		}
		fmt.Fprintf(&modes, "\n        <label class=\"mode\"><input type=\"radio\" name=\"audioMode\" value=\"%s\"%s> %s</label>", m.Key, checked, html.EscapeString(m.Label))
	}
	savedNote := ""
	if saved {
		savedNote = `<p class="saved" role="status">Saved. You can go back to Stremio.</p>`
	}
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
      <select id="audioLang" name="audioLang">` + strings.Join(langs, "") + `</select>
      <p class="hint" id="hint">` + html.EscapeString(audioHint(short)) + `</p>
    </fieldset>
    <fieldset>
      <legend>Sources with that audio</legend>` + modes.String() + `
    </fieldset>
    <fieldset>
      <label class="label" for="sources">Torrent add-ons</label>
      <textarea id="sources" name="sources" rows="3" spellcheck="false" placeholder="Empty: the torrent add-ons installed in Stremio">` + html.EscapeString(strings.Join(v.Sources, "\n")) + `</textarea>
      <p class="hint">Leave empty to use the torrent add-ons installed in Stremio (Torrentio if FastPick can't tell). To use others, paste up to ` + fmt.Sprint(MaxSources) + ` install links, one per line.</p>
    </fieldset>
    <button type="submit">Save</button>
    ` + savedNote + `
  </form>
</main>
<script>
  const sel = document.getElementById('audioLang'), out = document.getElementById('hint'), hint = ` + hintScript + `;
  sel.addEventListener('change', () => { out.textContent = hint(sel.selectedOptions[0].dataset.short); });
</script>
</body>
</html>`
}
