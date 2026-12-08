// Parse a Torrentio stream and score the quality you can actually see on your screen.
const parseSize = (s) => { const m = s?.match(/([\d.]+)\s*([GM])B/); return m ? Number(m[1]) * (m[2] === 'G' ? 1073741824 : 1048576) : null; };

// How much picture a codec gets out of each bit, relative to H.264.
const CODEC_EFFICIENCY = { av1: 2.0, hevc: 1.6, h264: 1.0 };
const SOURCE_SCORE = { bluray: 1, webdl: 0.9, webrip: 0.75, hdtv: 0.5, other: 0.4 };

// Torrentio's layout (name, then title lines with 👤 seeders and 💾 size); other torrent add-ons put the text in
// "description" and the size in behaviorHints.videoSize.
export function parseCandidate(s) {
  const lines = (s.title ?? s.description ?? '').split('\n');
  const meta = lines.find((l) => l.includes('👤')) || '';
  const text = `${s.name} ${lines.slice(0, 2).join(' ')} ${s.behaviorHints?.filename || ''}`;
  const res = Number(text.match(/\b(2160|1440|1080|720|576|480|360)p\b/i)?.[1] || (/\b4k\b/i.test(text) ? 2160 : 0));
  const codec = /\b(av1)\b/i.test(text) ? 'av1' : /\b(x265|h\.?265|hevc)\b/i.test(text) ? 'hevc' : 'h264';
  const source = /\b(blu-?ray|bdrip|brrip)\b/i.test(text) ? 'bluray' : /\bweb-?dl\b/i.test(text) ? 'webdl'
    : /\bweb-?rip\b/i.test(text) ? 'webrip' : /\bweb\b/i.test(text) ? 'webdl' : /\bhdtv\b/i.test(text) ? 'hdtv' : 'other';
  const videoSize = s.behaviorHints?.videoSize;
  const sizeText = meta.match(/💾\s*([\d.]+\s*[GM]B)/)?.[1] || (videoSize ? `${(videoSize / 1073741824).toFixed(1)} GB` : null);
  const seederText = meta.match(/👤\s*(\d+)/)?.[1]; // (no count: null, not 0 = nobody seeding)
  const fileName = s.behaviorHints?.filename || (lines.length > 2 ? lines[1] : '');
  return {
    raw: s, text: lines.join('\n'), hash: s.infoHash.toLowerCase(), idx: s.fileIdx ?? 0, firstLine: lines[0], res, codec, source,
    seeders: seederText ? Number(seederText) : null, sizeText, size: videoSize || parseSize(sizeText),
    extra: /\b(sample|featurettes?|extras?|trailer|behind[ ._-]the[ ._-]scenes|histories)\b/i.test(fileName),
  };
}

// Lowest bitrate a real video at this resolution has (below it, Torrentio matched a sample/extra from a pack).
const MIN_PLAUSIBLE_MBPS = { 2160: 1.5, 1440: 1, 1080: 0.5, 720: 0.3 };
export function looksLikeWrongFile(c, runtimeSec) {
  if (c.extra) return true;
  if (!c.size) return false;
  return (c.size * 8) / runtimeSec / 1e6 < (MIN_PLAUSIBLE_MBPS[c.res] ?? 0.15);
}

// "Fill" = how close the file's codec-adjusted bitrate is to the point where more bitrate stops being visible at
// its resolution (visibleMbpsAt1080 of H.264 at 1080p, scaled by pixel count). A starved file looks like a lower
// resolution, so the visible resolution is res * sqrt(fill): a 1080p AV1 file at 0.9 Mbps ranks below a full-bitrate
// 720p file, and among 1080p files the better-fed one wins. Resolution is capped at the screen (maxHeight).
export function qualityScore(c, cfg) {
  const res = Math.min(c.res || 480, cfg.maxHeight || 2160);
  const transparentMbps = (cfg.visibleMbpsAt1080 * res * res) / (1080 * 1080);
  const mbps = c.required ? (c.required * 8) / 1e6 : null;
  const fill = mbps === null ? 0.6 : Math.min(1, (mbps * CODEC_EFFICIENCY[c.codec]) / transparentMbps);
  return res * Math.sqrt(fill) * 10 + fill * 8 + SOURCE_SCORE[c.source] * 2;
}
