// HTTP fakes for FastPick's external boundaries: Stremio's streaming server, Torrentio and Cinemeta.
import http from 'node:http';

const MB = 1048576;

class FakeHttp {
  async start() {
    this.server = http.createServer((req, res) => this.route(req, res));
    await new Promise((r) => this.server.listen(0, '127.0.0.1', r));
    this.url = `http://127.0.0.1:${this.server.address().port}`;
    return this;
  }

  json(res, body) { res.writeHead(200, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(body)); }

  stop() { this.server.closeAllConnections?.(); return new Promise((r) => this.server.close(r)); }
}

// Torrents share one internet line: each engine gets min(its swarm's capacity, its fair share of the line),
// ramping up over rampMs like real peers connecting. Engines keep downloading until removed (as measured on Stremio).
export class FakeStremio extends FakeHttp {
  constructor({ lineCap = 6 * MB, rampMs = 100 } = {}) {
    super();
    Object.assign(this, { lineCap, rampMs, swarms: new Map(), engines: new Map(), removed: [], created: [], probed: [], readers: new Map(), up: true });
  }

  // delayMs: time before the first peer answers; rampMs: time to reach full speed after that (slow swarms take
  // longer, and start over each time the torrent is re-opened); audio: the file's audio track languages
  addSwarm(hash, { cap = 0, delayMs = 0, rampMs, audio = ['eng'] } = {}) { this.swarms.set(hash, { cap, delayMs, rampMs, audio }); }

  speed(hash) {
    const e = this.engines.get(hash); const s = this.swarms.get(hash);
    if (!e || !s || !s.cap) return 0;
    const active = [...this.engines.keys()].filter((h) => this.swarms.get(h)?.cap > 0).length;
    const age = Date.now() - e.created - s.delayMs;
    if (age <= 0) return 0;
    const ramp = Math.min(1, age / (s.rampMs ?? this.rampMs));
    return Math.min(s.cap, this.lineCap / active) * ramp;
  }

  route(req, res) {
    if (!this.up) { req.socket.destroy(); return; }
    const p = new URL(req.url, 'http://x').pathname.split('/').filter(Boolean);
    if (p[0] === 'settings') return this.json(res, { ok: true });
    if (p[0] === 'hlsv2' && p[1] === 'probe') { // like ffprobe through the server: reading the file opens its engine
      const [hash] = new URL(new URL(req.url, 'http://x').searchParams.get('mediaURL')).pathname.split('/').filter(Boolean);
      if (!this.engines.has(hash)) { this.engines.set(hash, { created: Date.now() }); this.created.push(hash); }
      this.probed.push(hash);
      const audio = this.swarms.get(hash)?.audio || [];
      return this.json(res, { format: { name: 'matroska' }, streams: audio.map((language) => ({ track: 'audio', language })) });
    }
    if (p[0] === 'stats.json') return this.json(res, Object.fromEntries([...this.engines.keys()].map((h) => [h, { downloadSpeed: this.speed(h), downloaded: 0, peers: 5 }])));
    const [hash, idx, leaf] = p;
    if (idx === 'remove') { this.engines.delete(hash); this.removed.push(hash); return this.json(res, {}); }
    if (leaf === 'stats.json') return this.json(res, this.engines.has(hash) ? { downloadSpeed: this.speed(hash), peers: 5 } : null);
    if (!this.engines.has(hash)) { this.engines.set(hash, { created: Date.now() }); this.created.push(hash); }
    res.writeHead(200, { 'Content-Type': 'video/mp4' });
    this.readers.set(hash, (this.readers.get(hash) || 0) + 1);
    const t = setInterval(() => res.write(Buffer.alloc(1024)), 50);
    req.on('close', () => { clearInterval(t); this.readers.set(hash, this.readers.get(hash) - 1); });
  }
}

// Serves Torrentio-style stream lists and Cinemeta runtimes.
export class FakeAddons extends FakeHttp {
  constructor() { super(); this.lists = new Map(); this.delays = new Map(); this.runtimeMin = 45; }

  // delayMs: how long Torrentio takes to answer for this title. A file with `plain` is listed the way many other
  // torrent add-ons do it: text in "description", size in behaviorHints.videoSize, no seeder count.
  setStreams(id, files, delayMs = 0) {
    this.delays.set(id, delayMs);
    this.lists.set(id, files.map((f) => (f.plain ? {
      name: `Other\n${f.res || '1080p'}`, description: f.name, infoHash: f.hash, fileIdx: 0, behaviorHints: { videoSize: f.sizeGB * 1073741824 },
    } : {
      name: `Torrentio\n${f.res || '1080p'}`,
      title: `${f.name}\n${f.file ? `${f.file}\n` : ''}👤 ${f.seeders ?? 50} 💾 ${f.sizeGB} GB ⚙️ Fake${f.flags ? `\n${f.flags}` : ''}`,
      infoHash: f.hash, fileIdx: 0, ...(f.file ? { behaviorHints: { filename: f.file } } : {}),
    })));
  }

  route(req, res) {
    const url = new URL(req.url, 'http://x').pathname;
    const stream = url.match(/\/stream\/\w+\/(.+)\.json$/);
    if (stream) {
      const id = decodeURIComponent(stream[1]);
      return setTimeout(() => this.json(res, { streams: this.lists.get(id) || [] }), this.delays.get(id) || 0);
    }
    if (url.startsWith('/meta/')) return this.json(res, { meta: { runtime: `${this.runtimeMin} min` } });
    res.writeHead(404); res.end();
  }
}

export { MB };
