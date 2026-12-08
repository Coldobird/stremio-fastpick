// Background monitors: playback detection, streaming-server watchdog, prediction self-check.
import { execFile, spawn } from 'node:child_process';
import path from 'node:path';
import fs from 'node:fs';

const run = (cmd, args) => new Promise((resolve) => execFile(cmd, args, { windowsHide: true }, (err, out) => resolve(err ? null : out)));

// Stremio's player (mpv inside stremio-shell-ng.exe) streams from the local server over a long-lived connection.
// Only player processes count: the Stremio UI (msedgewebview2) keeps idle keep-alive connections open while browsing.
export class PlaybackMonitor {
  static PLAYERS = new Set(['stremio-shell-ng.exe', 'stremio.exe', 'mpv.exe', 'vlc.exe', 'mpc-hc64.exe', 'mpc-be64.exe']);
  // macOS / Linux process names (lsof shows them without ".exe", sometimes cut to 9 characters)
  static UNIX_PLAYERS = /^(stremio|mpv|vlc|iina)/i;

  constructor({ serverPort, onStart, log }) {
    Object.assign(this, { serverPort, onStart, log, active: false, streak: 0, playerPids: new Set(), polls: 0 });
  }

  start(intervalMs = 2000) { this.timer = setInterval(() => this.poll(), intervalMs); }

  async poll() {
    const pids = process.platform === 'win32' ? await this.windowsPlayers() : await this.unixPlayers();
    if (pids === null) return;
    this.streak = pids.length ? this.streak + 1 : 0;
    const was = this.active;
    this.active = this.streak >= 2;
    if (this.active && !was) { this.log({ type: 'playback', pids: [...new Set(pids)] }); this.onStart(); }
  }

  // Player processes connected to the streaming server (null: could not tell).
  async windowsPlayers() {
    if (this.polls++ % 5 === 0) { // processes rarely change: refresh every 5th poll
      const out = await run('tasklist', ['/FO', 'CSV', '/NH']);
      if (out) this.playerPids = new Set(out.split('\n').map((l) => l.trim().slice(1, -1).split('","'))
        .filter((p) => PlaybackMonitor.PLAYERS.has(p[0]?.toLowerCase())).map((p) => Number(p[1])));
    }
    const out = await run('netstat', ['-ano', '-p', 'TCP']);
    if (!out) return null;
    return out.split('\n').map((l) => l.trim().split(/\s+/))
      .filter((p) => p[3] === 'ESTABLISHED' && p[2]?.endsWith(`:${this.serverPort}`) && this.playerPids.has(Number(p[4])))
      .map((p) => p[4]);
  }

  // lsof -F lists "p<pid>" then "c<command>" for each process with an established connection to the server.
  // Without lsof, playback cannot be detected: logged once, and testing goes on as if nothing played.
  async unixPlayers() {
    const { out, missing } = await new Promise((resolve) => execFile('lsof', ['-nP', `-iTCP@127.0.0.1:${this.serverPort}`, '-sTCP:ESTABLISHED', '-Fpc'],
      (err, stdout) => resolve({ out: err ? '' : String(stdout), missing: err?.code === 'ENOENT' })));
    if (missing) {
      if (!this.warned) { this.warned = true; this.log({ type: 'error', err: 'lsof is not installed: FastPick cannot tell when you start playing' }); }
      return null;
    }
    const pids = []; let pid = null; // (lsof exits with an error, and prints nothing, when nothing is connected)
    for (const line of out.split('\n')) {
      if (line[0] === 'p') pid = line.slice(1);
      // (the streaming server itself, "stremio-runtime" or node, is not a player)
      else if (line[0] === 'c' && PlaybackMonitor.UNIX_PLAYERS.test(line.slice(1)) && !/^cstremio-r|server|runtime|node/i.test(line)) pids.push(pid);
    }
    return pids;
  }
}

// stremio-runtime has died on its own several times while the app stayed open (every stream then fails).
// If the app is running but the server is gone, start it exactly the way the app does.
export class ServerWatchdog {
  // outFile: where the restarted server's own output goes (to find out why it dies).
  constructor({ stremio, stremioDir, log, outFile = null }) { Object.assign(this, { stremio, stremioDir, log, outFile, downChecks: 0 }); }

  // Windows only: it restarts the server the way the Windows app (stremio-shell-ng) starts it.
  start(intervalMs = 5000) { if (process.platform === 'win32' && this.stremioDir) this.timer = setInterval(() => this.check(), intervalMs); }

  async check() {
    if (this.checking) return; // a check can take up to ~8 s when the server hangs; never overlap them
    this.checking = true;
    try { await this.checkOnce(); } finally { this.checking = false; }
  }

  async checkOnce() {
    this.downChecks = (await this.stremio.isUp()) ? 0 : this.downChecks + 1;
    if (this.downChecks < 2 || Date.now() - (this.lastStart || 0) < 30000) return;
    const out = (await run('tasklist', ['/FO', 'CSV', '/NH']))?.toLowerCase() || '';
    if (!out.includes('"stremio-shell-ng.exe"') || out.includes('"stremio-runtime.exe"')) return; // app closed, or server still starting
    this.lastStart = Date.now();
    const output = this.outFile ? fs.openSync(this.outFile, 'a') : 'ignore';
    const p = spawn(path.join(this.stremioDir, 'stremio-runtime.exe'), [path.join(this.stremioDir, 'server.js')],
      { cwd: this.stremioDir, detached: true, stdio: ['ignore', output, output], windowsHide: true });
    p.on('exit', (code, signal) => this.log({ type: 'watchdog', action: 'stremio-runtime exited', code, signal }));
    p.unref();
    this.log({ type: 'watchdog', action: 'restarted stremio-runtime', pid: p.pid });
  }
}

// When a predicted torrent is actually played, compare real download progress with what playback needs.
export class SelfCheck {
  constructor({ stremio, predictions, playback, cfg, log }) { Object.assign(this, { stremio, predictions, playback, cfg, log, watching: new Map() }); }

  start(intervalMs = 5000) { this.timer = setInterval(() => this.check(), intervalMs); }

  async check() {
    const stats = await this.stremio.allStats();
    if (!stats) return;
    const now = Date.now();
    if (this.playback.active && !this.watching.size) {
      const best = [...this.predictions.keys()].filter((h) => stats[h]?.downloadSpeed > 30000).sort((a, b) => stats[b].downloadSpeed - stats[a].downloadSpeed)[0];
      if (best) this.watching.set(best, { startAt: now, startDl: stats[best].downloaded, samples: [] });
    }
    for (const [hash, w] of this.watching) {
      const p = this.predictions.get(hash); const e = stats[hash];
      const t = (now - w.startAt) / 1000;
      if (e) w.samples.push([t, e.downloaded - w.startDl]);
      if (e && this.playback.active && t < this.cfg.checkSeconds) continue;
      if (w.samples.length > 3) {
        const [lastT, lastGot] = w.samples[w.samples.length - 1];
        let worstLead = Infinity; // downloaded since start must stay ahead of bitrate * time
        for (const [ts, got] of w.samples) worstLead = Math.min(worstLead, got - p.required * ts);
        this.log({ type: 'check', id: p.id, title: p.title, predictedSafe: p.safe, predictedLB: Math.round(p.lb), required: Math.round(p.required),
          actualAvg: Math.round(lastGot / lastT), ratioActualToPredicted: p.lb ? +((lastGot / lastT) / p.lb).toFixed(2) : null, keptUp: worstLead >= 0, seconds: Math.round(t) });
      }
      this.predictions.delete(hash); this.watching.delete(hash);
    }
    for (const [hash, p] of this.predictions) if (!this.watching.has(hash) && now - p.at > 30 * 60 * 1000) this.predictions.delete(hash);
  }
}
