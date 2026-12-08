// Live seeder/leecher counts via UDP tracker scrape (BEP 15). Takes the max over trackers.
import dgram from 'node:dgram';
import crypto from 'node:crypto';

function scrapeOne(host, port, hashes, timeout) {
  return new Promise((resolve) => {
    const sock = dgram.createSocket('udp4');
    const done = (v) => { clearTimeout(timer); try { sock.close(); } catch {} resolve(v); };
    const timer = setTimeout(() => done(null), timeout);
    sock.on('error', () => done(null));
    sock.on('message', (msg) => {
      const action = msg.readUInt32BE(0);
      if (action === 0 && msg.length >= 16) {
        const req = Buffer.alloc(16 + 20 * hashes.length);
        msg.copy(req, 0, 8, 16); req.writeUInt32BE(2, 8); crypto.randomBytes(4).copy(req, 12);
        hashes.forEach((h, i) => Buffer.from(h, 'hex').copy(req, 16 + 20 * i));
        sock.send(req, port, host);
      } else if (action === 2) {
        const out = {};
        hashes.forEach((h, i) => { const o = 8 + 12 * i; if (o + 12 <= msg.length) out[h] = { s: msg.readUInt32BE(o), l: msg.readUInt32BE(o + 8) }; });
        done(out);
      } else done(null);
    });
    const conn = Buffer.alloc(16);
    conn.writeBigUInt64BE(0x41727101980n, 0); conn.writeUInt32BE(0, 8); crypto.randomBytes(4).copy(conn, 12);
    sock.send(conn, port, host);
  });
}

export async function liveSeeders(hashes, trackers, timeout = 2500) {
  const chunks = [];
  for (let i = 0; i < hashes.length; i += 70) chunks.push(hashes.slice(i, i + 70));
  const results = await Promise.all(trackers.flatMap(([h, p]) => chunks.map((c) => scrapeOne(h, p, c, timeout))));
  const out = {};
  for (const r of results) if (r) for (const [h, v] of Object.entries(r)) {
    const o = out[h] || (out[h] = { s: 0, l: 0 });
    o.s = Math.max(o.s, v.s); o.l = Math.max(o.l, v.l);
  }
  return out;
}
