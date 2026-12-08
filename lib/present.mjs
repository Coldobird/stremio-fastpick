// What Stremio shows: one row per file (verdict first, then file name, then numbers).
const mb = (b) => (b / 1048576).toFixed(b >= 10485760 ? 0 : 1);
const fmtWait = (s) => (s < 90 ? `${Math.ceil(s)} s` : `${Math.ceil(s / 60)} min`);
const ago = (ms) => `${Math.max(1, Math.round(ms / 60000))} min ago`;

function verdictLine(v, anyData, deadSeconds) {
  const x = v.ratio !== undefined ? `${v.alone ? '' : '≥'}${v.ratio.toFixed(1)}× the speed it needs` : '';
  switch (v.kind) {
    case 'safe': return `✅ Plays smoothly · ${x}`;
    case 'border': return `🟡 Might pause · ${x}`;
    case 'wait': return `⏳ Let it load ~${fmtWait(v.wait)} first · ${x}`;
    case 'slow': return `🐢 Too slow · ${x}`;
    case 'testing': return '🔄 Testing…';
    case 'nopeers': return '❌ Nobody is seeding';
    case 'wrongfile': return '⚠️ Probably not this video (a sample/extra, or the file is far too small)';
    case 'dead': return anyData ? `❌ No data in ${deadSeconds} s — dead` : '❓ No data from any source — check Stremio / internet';
    default: return '· Not tested';
  }
}

function numbersLine(c, st, v) {
  const parts = [];
  if (v.lb !== undefined) {
    const how = `${v.alone ? 'alone' : 'shared test'}${st?.cached && !st?.solo ? `, ${ago(Date.now() - st.cached.at)}` : ''}`;
    parts.push(`⬇ ${v.alone ? '' : '≥'}${mb(v.lb)} MB/s (${how}) · needs ${mb(c.required)}`);
  } else parts.push(`needs ${mb(c.required)} MB/s`);
  if (c.sizeText) parts.push(`💾 ${c.sizeText}`);
  parts.push(`👤 ${c.live ? c.live.s : c.seeders ?? '?'}`);
  return parts.join(' · ');
}

// The chosen audio language: 🗣️PT = the file has it (checked), 🗣️PT? = the title says so, 🔇PT = checked, it doesn't.
function audioLabel(audio, c) {
  const s = audio.status(c);
  return s === 'yes' ? ` 🗣️${audio.short}` : s === 'likely' ? ` 🗣️${audio.short}?` : s === 'no' ? ` 🔇${audio.short}` : '';
}

export function presentStreams(test) {
  if (test.error) return [];
  if (!test.cands?.length) return test.tio || [];
  if (!test.serverUp) {
    return test.tio.map((s) => ({ ...s, name: 'FastPick\nnot tested', title: `⚠️ Stremio's streaming server is not running — not tested\n${s.title ?? s.description ?? ''}`, description: undefined }));
  }
  const anyData = [...test.testers.values()].some((t) => t.par?.firstDl || t.solo?.firstDl || t.cached);
  let items = test.items();
  // "Show only those": files checked and found without the language go too (unless nothing would be left).
  if (test.audio.mode === 'only' && test.audio.lang) {
    const kept = items.filter(({ c }) => test.audio.status(c) !== 'no');
    if (kept.length) items = kept;
  }
  // The ⭐ marks a source that may play: never a dead one, one nobody seeds, or a sample/extra.
  const starred = (i, v) => i === 0 && !['dead', 'nopeers', 'wrongfile'].includes(v.kind);
  const rows = items.map(({ c, st, v }, i) => ({
    ...c.raw,
    name: `FastPick${starred(i, v) ? ' ⭐' : ''}\n${c.res ? c.res + 'p' : '?'}${v.kind === 'safe' ? ' ✅' : ''}${audioLabel(test.audio, c)}`,
    title: `${verdictLine(v, anyData, test.cfg.deadSeconds)}\n${c.firstLine}\n${numbersLine(c, st, v)}`,
    description: undefined, // (other add-ons' text field; Stremio would show it instead of the title)
  }));
  return test.running ? [statusRow(test), ...rows] : rows;
}

// Shown first when the list can no longer update itself in the app (see StremioUi.offReason).
export function refreshOffRow(test) {
  return { name: 'ℹ️ Info\n⚠️ no auto-update', title: 'Restart Stremio to turn it back on', externalUrl: reopenUrl(test), behaviorHints: { notWebReady: true } };
}

const roundUp5 = (s) => Math.max(5, Math.ceil(s / 5) * 5);
const reopenUrl = (test) => `stremio:///detail/${test.type}/${test.id.split(':')[0]}/${encodeURIComponent(test.id)}`;

// Shown first while the test still runs: how long until the best is confirmed. Labelled "ℹ️ Info" so it does not
// look like a source. Tapping it reopens the title.
function statusRow(test) {
  return {
    name: test.slowSources ? `ℹ️ Info\n🐢 slow sources${test.round > 1 ? ` · round ${test.round}` : ''}` : `ℹ️ Info\n🔄 ~${roundUp5(test.secondsLeft())} s`,
    title: test.slowSources ? 'Finding a good one may take a few minutes · this list updates by itself' : 'Still testing · this list updates by itself',
    externalUrl: reopenUrl(test),
    behaviorHints: { notWebReady: true },
  };
}

