// FastPick: local Stremio addon that wraps Torrentio, measures the real download speed of the candidates through
// Stremio's own streaming server, and lists first the best quality that will not buffer.
// Started hidden at login by "Startup\FastPick (Stremio addon).vbs". Manifest: http://127.0.0.1:7777/manifest.json
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { loadConfig } from './lib/config.mjs';
import { App } from './lib/app.mjs';
import { PlaybackMonitor, ServerWatchdog, SelfCheck } from './lib/monitors.mjs';
import { StremioUi } from './lib/stremio-ui.mjs';

const DIR = path.dirname(fileURLToPath(import.meta.url));
const LOG = path.join(DIR, 'fastpick-log.jsonl');
const LOG_MAX_BYTES = 5 * 1048576; // then the log starts over (the previous one is kept as fastpick-log.old.jsonl)
const log = (o) => {
  try {
    if (fs.existsSync(LOG) && fs.statSync(LOG).size > LOG_MAX_BYTES) fs.renameSync(LOG, LOG.replace('.jsonl', '.old.jsonl'));
    fs.appendFileSync(LOG, JSON.stringify({ at: new Date().toISOString(), ...o }) + '\n');
  } catch {} // a log that cannot be written (read-only folder) never stops FastPick
};
process.on('uncaughtException', (e) => log({ type: 'error', err: `uncaught: ${e.stack || e}` }));
process.on('unhandledRejection', (e) => log({ type: 'error', err: `unhandled: ${e?.stack || e}` }));

const cfg = loadConfig(DIR);
const playback = new PlaybackMonitor({ serverPort: Number(new URL(cfg.stremioServer).port), log, onStart: () => app.onPlaybackStart() });
const app = new App({ cfg, log, playback, logFile: LOG, stateFile: path.join(DIR, 'fastpick-state.json'), settingsFile: path.join(DIR, 'settings.json'), historyFile: path.join(DIR, 'show-history.json'), ui: cfg.autoRefresh ? new StremioUi() : null });
playback.start();
new ServerWatchdog({ stremio: app.stremio, stremioDir: process.env.LOCALAPPDATA ? path.join(process.env.LOCALAPPDATA, 'Programs', 'Stremio') : null, log, outFile: path.join(DIR, 'stremio-runtime.log') }).start();
new SelfCheck({ stremio: app.stremio, predictions: app.predictions, playback, cfg, log }).start();
app.listen().then((port) => console.log(`FastPick on http://127.0.0.1:${port}/manifest.json`));
