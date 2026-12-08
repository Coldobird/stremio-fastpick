// Client for Stremio's local streaming server (stremio-runtime, normally http://127.0.0.1:11470).
import { execFile } from 'node:child_process';
export class StremioServer {
  // mayStopProbes(): false while you watch something (Stremio probes the file you play too).
  constructor(baseUrl, mayStopProbes) {
    this.base = baseUrl;
    this.mayStopProbes = mayStopProbes;
    this.removed = new Set(); // hashes already removed (and not re-opened since)
    this.probing = new Map(); // hash -> running audio probe
  }

  // Under heavy load the server can take a few seconds to answer, so one slow reply is not "down".
  async isUp(timeoutMs = 4000, tries = 2) {
    for (let i = 0; i < tries; i++) {
      const ok = await fetch(`${this.base}/settings`, { signal: AbortSignal.timeout(timeoutMs) }).then((r) => r.ok, () => false);
      if (ok) return true;
    }
    return false;
  }

  // Reading the file over HTTP makes the engine fetch pieces from the start, exactly like playback does.
  // Returns an AbortController; aborting stops reading (the engine itself keeps downloading until removed).
  openReader(hash, idx) {
    this.removed.delete(hash);
    const ac = new AbortController();
    (async () => {
      try { const r = await fetch(`${this.base}/${hash}/${idx}`, { signal: ac.signal }); for await (const _ of r.body); } catch {}
    })();
    return ac;
  }

  stats(hash, idx) {
    return fetch(`${this.base}/${hash}/${idx}/stats.json`, { signal: AbortSignal.timeout(900) }).then((r) => r.json()).catch(() => null);
  }

  allStats() {
    return fetch(`${this.base}/stats.json`, { signal: AbortSignal.timeout(3000) }).then((r) => r.json()).catch(() => null);
  }

  // Audio tracks of a torrent that is downloading, via Stremio's ffprobe: [{ language, title }], or null.
  // A probe reads the file through the server, which would re-create a removed engine, so it only starts while the
  // engine is open, and a remove asked for meanwhile waits until it ends.
  probeAudio(hash, idx, timeoutMs = 20000) {
    if (this.removed.has(hash)) return Promise.resolve(null);
    const media = `${this.base}/${hash}/${idx}`;
    const p = fetch(`${this.base}/hlsv2/probe?mediaURL=${encodeURIComponent(media)}`, { signal: AbortSignal.timeout(timeoutMs) })
      .then((r) => r.json())
      .then((j) => (Array.isArray(j?.streams) ? j.streams.filter((s) => s.track === 'audio').map((s) => ({ language: s.language, title: s.title })) : null))
      .catch(() => this.stopProbe(hash).then(() => null));
    this.probing.set(hash, p);
    return p.finally(() => this.probing.delete(hash));
  }

  // The server's ffprobe has its own 2-minute limit and ignores the request going away; while it runs it keeps
  // reading, so a slow torrent kept downloading long after FastPick gave up on it. Stops that ffprobe (found by the
  // torrent's hash in its command line).
  stopProbe(hash) {
    if (!/^[0-9a-f]{40}$/i.test(hash) || !this.mayStopProbes()) return Promise.resolve();
    const [cmd, args] = process.platform === 'win32'
      ? ['powershell.exe', ['-NoProfile', '-Command', `Get-CimInstance Win32_Process -Filter "Name='ffprobe.exe'" | Where-Object { $_.CommandLine -like '*${hash}*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }`]]
      : ['pkill', ['-f', `ffprobe.*${hash}`]];
    return new Promise((resolve) => execFile(cmd, args, { windowsHide: true, timeout: 15000 }, () => resolve()));
  }

  // Removing the same engine twice crashes Stremio's server (its storage closes a file handle that is already
  // null: "The fd argument must be of type number. Received null"), so each engine is removed only once.
  remove(hash) {
    if (this.removed.has(hash)) return Promise.resolve();
    this.removed.add(hash);
    // (re-opened while waiting for a probe: the remove is dropped, so a later one still happens exactly once)
    return Promise.resolve(this.probing.get(hash)).then(() => this.removed.has(hash) && fetch(`${this.base}/${hash}/remove`)).catch(() => {});
  }
}

// Keeps reading the top pick for a while after testing, so peers stay connected and a buffer exists when you click.
export class WarmPool {
  constructor(stremio) { this.stremio = stremio; this.readers = new Map(); } // hash -> { ac, timer }

  has(hash) { return this.readers.has(hash); }

  add(c, ms, ac = null) {
    if (this.readers.has(c.hash)) return;
    const reader = ac || this.stremio.openReader(c.hash, c.idx);
    const timer = setTimeout(() => this.drop(c.hash), ms);
    this.readers.set(c.hash, { ac: reader, timer });
  }

  drop(hash) {
    const r = this.readers.get(hash);
    if (!r) return;
    clearTimeout(r.timer); r.ac.abort(); this.readers.delete(hash);
  }

  dropAll() { for (const hash of [...this.readers.keys()]) this.drop(hash); }
}
