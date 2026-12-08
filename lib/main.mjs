// Starts FastPick with its files (config, settings, log, state) in one folder: the source folder for `npm start`,
// the install folder for FastPick.exe. Manifest: http://127.0.0.1:7777/manifest.json
import fs from 'node:fs';
import path from 'node:path';
import { loadConfig } from './config.mjs';
import { App } from './app.mjs';
import { PlaybackMonitor, ServerWatchdog, SelfCheck } from './monitors.mjs';
import { StremioUi } from './stremio-ui.mjs';

const LOG_MAX_BYTES = 5 * 1048576; // then the log starts over (the previous one is kept as fastpick-log.old.jsonl)

export function startFastPick(dir, logoFile) {
  const logFile = path.join(dir, 'fastpick-log.jsonl');
  const log = (o) => {
    try {
      if (fs.existsSync(logFile) && fs.statSync(logFile).size > LOG_MAX_BYTES) fs.renameSync(logFile, logFile.replace('.jsonl', '.old.jsonl'));
      fs.appendFileSync(logFile, JSON.stringify({ at: new Date().toISOString(), ...o }) + '\n');
    } catch {} // a log that cannot be written (read-only folder) never stops FastPick
  };
  process.on('uncaughtException', (e) => log({ type: 'error', err: `uncaught: ${e.stack || e}` }));
  process.on('unhandledRejection', (e) => log({ type: 'error', err: `unhandled: ${e?.stack || e}` }));

  const cfg = loadConfig(dir);
  const playback = new PlaybackMonitor({ serverPort: Number(new URL(cfg.stremioServer).port), log, onStart: () => app.onPlaybackStart() });
  const app = new App({ cfg, log, playback, logFile, logoFile, stateFile: path.join(dir, 'fastpick-state.json'), settingsFile: path.join(dir, 'settings.json'), historyFile: path.join(dir, 'show-history.json'), ui: cfg.autoRefresh ? new StremioUi() : null });
  playback.start();
  new ServerWatchdog({ stremio: app.stremio, stremioDir: process.env.LOCALAPPDATA ? path.join(process.env.LOCALAPPDATA, 'Programs', 'Stremio') : null, log, outFile: path.join(dir, 'stremio-runtime.log') }).start();
  new SelfCheck({ stremio: app.stremio, predictions: app.predictions, playback, cfg, log }).start();
  return app.listen();
}
