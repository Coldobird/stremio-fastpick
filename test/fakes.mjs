// HTTP fake of Lite's external boundaries: torrent add-ons (Torrentio and others) and Cinemeta.
import http from 'node:http';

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
