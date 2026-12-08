// Behaviour tests: FastPick runs for real against HTTP fakes of Stremio's server and Torrentio, with fast timings.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import http from 'node:http';
import { App } from '../lib/app.mjs';
import { DEFAULTS } from '../lib/config.mjs';
import { qualityScore } from '../lib/quality.mjs';
import { lowerBound } from '../lib/speed.mjs';
import { FakeStremio, FakeAddons, MB } from './fakes.mjs';

const hashOf = (n) => n.toString(16).padStart(40, '0');

// Waits until cond() holds; fails instead of hanging.
async function waitFor(cond, ms = 5000) {
  const end = Date.now() + ms;
  while (!cond()) {
    if (Date.now() > end) throw new Error('timed out waiting');
    await new Promise((r) => setTimeout(r, 20));
  }
}

// The Stremio app: shows the title last opened; a refresh asks FastPick for that title's list again.
// connected = its debug port answers (otherwise FastPick cannot refresh it).
class FakeStremioApp {
  constructor(scenario, connected) { Object.assign(this, { scenario, connected, page: null, refreshed: [], failures: 0 }); }

  // The next n refreshes time out (the app is busy).
  failNext(n) { this.failures = n; }

  async reachable() { return this.connected; }

  // Open but not refreshable (a Stremio update dropped its debug port): the reason, or null.
  async offReason() { return this.connected ? null : this.off ?? null; }

  async showing(type, id) { return this.connected ? this.page === id : null; }

  async refresh(type, id) {
    if (!this.connected) return 'Stremio debug port not reachable';
    if (this.page !== id) return 'showing another title';
    if (this.failures > 0) { this.failures--; return 'timed out'; }
    this.refreshed.push(await this.scenario.fetchList(id, type));
    return 'refreshed';
  }
}

// A home line, a set of torrents for one title, and FastPick talking to them.
class Scenario {
  constructor({ lineCap = 6 * MB, connected = false } = {}) {
    this.stremio = new FakeStremio({ lineCap });
    this.addons = new FakeAddons();
    this.stremioApp = new FakeStremioApp(this, connected);
    this.playback = { active: false };
    this.logs = [];
    this.nextHash = 1;
  }

  // file: { name, sizeGB, cap (bytes/s when alone; 0 = dead swarm), seeders, res }
  title(id, files, { torrentioMs = 0 } = {}) {
    for (const f of files) {
      f.hash ??= hashOf(this.nextHash++);
      this.stremio.addSwarm(f.hash, { cap: f.cap, delayMs: f.delayMs, rampMs: f.rampMs, audio: f.audio });
    }
    this.addons.setStreams(id, files, torrentioMs);
    return files;
  }

  async start(cfg = {}) {
    await this.stremio.start(); await this.addons.start();
    this.app = new App({
      cfg: { ...DEFAULTS, port: 0, stremioServer: this.stremio.url, torrentioUrl: this.addons.url, cinemetaUrl: this.addons.url,
        trackers: [], tickMs: 40, parallelSec: 0.4, parallelMaxSec: 0.8, deadSeconds: 0.5, firstAnswerMs: 8000, sessionMaxSec: 10, warmSeconds: 1, ...cfg },
      log: (o) => this.logs.push(o), playback: this.playback, ui: this.stremioApp,
    });
    this.port = await this.app.listen(0);
    return this;
  }

  open(id, type = 'series') {
    this.stremioApp.page = id;
    return this.fetchList(id, type);
  }

  async fetchList(id, type = 'series') {
    const t0 = Date.now();
    const body = await fetch(`http://127.0.0.1:${this.port}/stream/${type}/${encodeURIComponent(id)}.json`).then((r) => r.json());
    return new StreamList(body.streams, Date.now() - t0);
  }

  // Torrents still being read (downloaded) for these files.
  reading(files) { return files.filter((f) => this.stremio.readers.get(f.hash) > 0).map((f) => f.name); }

  // Like saving the Configure page.
  async configure(values) {
    const html = await fetch(`http://127.0.0.1:${this.port}/configure`, { method: 'POST', body: new URLSearchParams(values) }).then((r) => r.text());
    assert.match(html, /Saved/);
  }

  // FastPick's log for a title: one "request" entry when a test's answer goes out, one "session" entry when it ends.
  logged(type, id) { return this.logs.filter((l) => l.type === type && l.id === id); }

  // Waits until the title's latest test is over; returns its "session" entry (why it stopped: .reason).
  async finished(id) {
    const ended = () => this.logged('session', id).length;
    await waitFor(() => ended() > 0 && ended() === this.logged('request', id).length, 30000);
    return this.logged('session', id).at(-1);
  }

  async stop() { await this.app.close(); await this.stremio.stop(); await this.addons.stop(); }
}

class StreamList {
  constructor(rows, ms) { this.rows = rows; this.ms = ms; this.files = rows.filter((r) => r.infoHash); }
  get pick() { return this.files[0]; }
  row(name) { return this.files.find((r) => r.title.split('\n')[1] === name); }
  verdict(name) { return this.row(name).title.split('\n')[0]; }
}

const withScenario = (fn, opts) => async () => { const s = new Scenario(opts); try { await fn(s); } finally { await s.stop(); } };

test('picks the best quality that is fast enough alone, even if it looked slow while sharing the line', withScenario(async (s) => {
  s.title('tt1:1:1', [
    { name: 'Show S01E01 1080p WEB-DL H264-BIG', sizeGB: 2.6, cap: 3 * MB },      // needs ~1 MB/s; on a 3 MB/s line: shared ~1, alone 3
    { name: 'Show S01E01 1080p x265-SMALL', sizeGB: 0.7, cap: 1.2 * MB },
    { name: 'Show S01E01 720p x264-OLD', sizeGB: 0.5, cap: 1 * MB, res: '720p' },
  ]);
  await s.start();
  const list = await s.open('tt1:1:1');
  assert.match(list.pick.title, /BIG/);
  assert.match(list.verdict('Show S01E01 1080p WEB-DL H264-BIG'), /^✅ Plays smoothly · [\d.]+× the speed it needs$/);
  assert.match(list.pick.title.split('\n')[2], /\(alone\)/);
}, { lineCap: 3 * MB }));

test('does not pick a file that cannot reach twice the speed it needs alone', withScenario(async (s) => {
  s.title('tt2:1:1', [
    { name: 'Show 1080p WEB-DL H264-WEAK', sizeGB: 2.6, cap: 1.3 * MB },
    { name: 'Show 1080p x265-FIT', sizeGB: 0.7, cap: 2 * MB },
  ]);
  await s.start();
  const list = await s.open('tt2:1:1');
  assert.match(list.pick.title, /FIT/);
  assert.match(list.verdict('Show 1080p WEB-DL H264-WEAK'), /^🟡 Might pause/);
}));

test('marks a swarm that sends nothing as dead and lists it last', withScenario(async (s) => {
  s.title('tt3:1:1', [
    { name: 'Show 1080p WEB-DL H264-DEAD', sizeGB: 2.6, cap: 0 },
    { name: 'Show 1080p x265-OK', sizeGB: 0.7, cap: 2 * MB },
  ]);
  await s.start();
  await s.open('tt3:1:1');
  await s.finished('tt3:1:1');
  const list = await s.open('tt3:1:1');
  assert.match(list.pick.title, /OK/);
  assert.match(list.verdict('Show 1080p WEB-DL H264-DEAD'), /^❌ No data/);
  assert.equal(list.files.at(-1).title.split('\n')[1], 'Show 1080p WEB-DL H264-DEAD');
}));

test('while still checking, a first row says how long is left; once done it is gone', withScenario(async (s) => {
  s.title('tt8:1:1', [
    { name: 'Show 1080p WEB-DL H264-A', sizeGB: 2.6, cap: 0.2 * MB }, // too slow: testing goes on past the answer
    { name: 'Show 1080p x265-B', sizeGB: 0.7, cap: 0.1 * MB },
  ]);
  await s.start({ firstAnswerMs: 150 });
  const during = await s.open('tt8:1:1');
  assert.equal(during.rows[0].infoHash, undefined);
  assert.match(during.rows[0].name, /^ℹ️ Info\n🔄 ~\d+ s$/);
  assert.equal(during.rows[0].title, 'Still testing · this list updates by itself');
  assert.match(during.rows[0].externalUrl, /^stremio:\/\/\/detail\/series\/tt8\/tt8%3A1%3A1$/);
  await s.finished('tt8:1:1');
  const after = await s.open('tt8:1:1');
  assert.ok(after.rows.every((r) => r.infoHash));
}));

test('when the Stremio app can be refreshed, the list comes at once and is refreshed with the final order', withScenario(async (s) => {
  s.title('tt10:1:1', [
    { name: 'Show 1080p WEB-DL H264-BEST', sizeGB: 2.6, cap: 3 * MB },
    { name: 'Show 720p x264-LIGHT', sizeGB: 0.4, cap: 1 * MB, res: '720p' },
  ]);
  await s.start(); // firstAnswerMs 8000: without the refresh the answer would wait for the result
  const shown = await s.open('tt10:1:1');
  assert.ok(shown.ms < 500, `answered after ${shown.ms} ms`);
  assert.match(shown.rows[0].name, /🔄/);
  assert.deepEqual(shown.files.map((r) => r.title.split('\n')[1]), ['Show 1080p WEB-DL H264-BEST', 'Show 720p x264-LIGHT'], 'in quality order');
  await s.finished('tt10:1:1');
  await waitFor(() => s.logs.some((l) => l.type === 'refresh'));
  assert.equal(s.stremioApp.refreshed.length, 1);
  const [now] = s.stremioApp.refreshed;
  assert.ok(now.rows.every((r) => r.infoHash), 'no "checking" row any more');
  assert.match(now.pick.title, /^✅[^\n]*\n[^\n]*BEST/);
}, { connected: true }));

test('a refresh never touches a title you have left', withScenario(async (s) => {
  s.title('tt11:1:1', [{ name: 'Show 1080p WEB-DL H264-A', sizeGB: 2.6, cap: 3 * MB, delayMs: 400 }]);
  s.title('tt12:1:1', [{ name: 'Show 1080p WEB-DL H264-B', sizeGB: 2.6, cap: 3 * MB }]);
  await s.start();
  await s.open('tt11:1:1');
  s.stremioApp.page = 'tt12:1:1'; // looking at another title's page, without FastPick being asked yet
  await s.finished('tt11:1:1');
  await waitFor(() => s.logs.some((l) => l.type === 'refresh'));
  assert.equal(s.stremioApp.refreshed.length, 0);
  assert.equal(s.logs.find((l) => l.type === 'refresh').result, 'showing another title');
}, { connected: true }));

test('audio "put them first": a dubbed source is the pick over a better one without that language', withScenario(async (s) => {
  s.title('tt13:1:1', [
    { name: 'Show 1080p WEB-DL H264-BIG', sizeGB: 2.6, cap: 3 * MB },
    { name: 'Show 720p Dublado-DUB', sizeGB: 0.5, cap: 2 * MB, res: '720p', flags: '🇬🇧 / 🇵🇹', audio: ['eng', 'por'] },
  ]);
  await s.start();
  await s.configure({ audioLang: 'pt', audioMode: 'prefer' });
  await s.open('tt13:1:1');
  await s.finished('tt13:1:1');
  await new Promise((r) => setTimeout(r, 200)); // the pick's probe
  const list = await s.open('tt13:1:1');
  assert.match(list.pick.title, /DUB/);
  assert.match(list.pick.name, /🗣️PT$/, 'checked: the file has Portuguese audio');
  assert.equal(list.files.length, 2);
}));

test('audio: a source whose title says "Dublado" but whose file has no Portuguese track loses the pick', withScenario(async (s) => {
  s.title('tt14:1:1', [
    { name: 'Show 1080p Dublado WEB-DL-FAKE', sizeGB: 2.6, cap: 3 * MB, audio: ['eng'] },
    { name: 'Show 720p Dublado-REAL', sizeGB: 0.5, cap: 2 * MB, res: '720p', audio: ['por'] },
  ]);
  await s.start();
  await s.configure({ audioLang: 'pt', audioMode: 'prefer' });
  await s.open('tt14:1:1');
  await s.finished('tt14:1:1');
  const list = await s.open('tt14:1:1');
  assert.match(list.pick.title, /REAL/);
  assert.match(list.row('Show 1080p Dublado WEB-DL-FAKE').name, /🔇PT$/);
  await new Promise((r) => setTimeout(r, 3500)); // test torrents are removed 3 s after the test
  // Only the pick is left (Stremio itself drops it 2 min after the pre-load stops): the probed file is gone.
  assert.deepEqual([...s.stremio.engines.keys()], [list.pick.infoHash], 'probes leave no other torrent downloading');
}));

test('audio "show only those": sources without the language are not listed', withScenario(async (s) => {
  s.title('tt15:1:1', [
    { name: 'Show 1080p WEB-DL H264-BIG', sizeGB: 2.6, cap: 3 * MB },
    { name: 'Show 720p Dublado-DUB', sizeGB: 0.5, cap: 2 * MB, res: '720p', audio: ['por'] },
  ]);
  await s.start();
  await s.configure({ audioLang: 'pt', audioMode: 'only' });
  await s.open('tt15:1:1');
  await s.finished('tt15:1:1');
  const list = await s.open('tt15:1:1');
  assert.deepEqual(list.files.map((r) => r.title.split('\n')[1]), ['Show 720p Dublado-DUB']);
}));

test('the Configure page shows the saved settings', withScenario(async (s) => {
  await s.start();
  await s.configure({ audioLang: 'es', audioMode: 'only' });
  const html = await fetch(`http://127.0.0.1:${s.port}/configure`).then((r) => r.text());
  assert.match(html, /<option value="es"[^>]* selected>Español<\/option>/);
  assert.match(html, /value="only" checked/);
  assert.match(html, /🗣️ES = has it/); // the example uses the chosen language
}));

test('while the title stays open, a slow-starting source is tested again for longer and becomes the pick', withScenario(async (s) => {
  s.title('tt17:4:10', [
    { name: 'Show 1080p BluRay x265-SLOWSTART', sizeGB: 1.0, cap: 1.2 * MB, rampMs: 1500 }, // 2x its need only after ~1 s
    { name: 'Show 720p x264-LIGHT', sizeGB: 0.4, cap: 1 * MB, res: '720p' },
  ]);
  await s.start(); // round 1 gives each file 0.4 s alone; rounds double it
  await s.open('tt17:4:10');
  const t = await s.finished('tt17:4:10');
  assert.equal(t.reason, 'best quality confirmed');
  assert.ok(s.logs.some((l) => l.type === 'round' && l.round >= 2), 'tested again in a later round');
  await waitFor(() => s.logs.some((l) => l.type === 'refresh' && l.why === 'test finished'));
  const [final] = s.stremioApp.refreshed.slice(-1);
  assert.match(final.pick.title, /^✅[^\n]*\nShow 1080p BluRay x265-SLOWSTART/);
}, { connected: true }));

test('when a longer round starts, the list is refreshed with the results so far', withScenario(async (s) => {
  s.title('tt20:4:10', [
    { name: 'Show 1080p BluRay x265-NEVERFAST', sizeGB: 1.0, cap: 0.5 * MB },
    { name: 'Show 720p x264-LIGHT', sizeGB: 0.4, cap: 1 * MB, res: '720p' },
  ]);
  await s.start({ refreshGapMs: 0 });
  await s.open('tt20:4:10');
  await waitFor(() => s.logs.some((l) => l.type === 'refresh' && l.why === 'new round'));
  const now = s.stremioApp.refreshed.at(-1);
  assert.match(now.rows[0].name, /🐢 slow sources · round \d/);
  assert.match(now.row('Show 1080p BluRay x265-NEVERFAST').title, /^🟡 Might pause/);
  s.stremioApp.page = null;
  await s.finished('tt20:4:10');
}, { connected: true }));

test('when none of the best files looks fast enough in the first step, the list warns it may take a few minutes', withScenario(async (s) => {
  s.title('tt21:4:10', [
    { name: 'Show 1080p BluRay x265-CRAWL', sizeGB: 1.0, cap: 0.15 * MB },
    { name: 'Show 1080p WEB-DL x264-CRAWL2', sizeGB: 1.2, cap: 0.15 * MB },
    { name: 'Show 720p x264-CRAWL3', sizeGB: 0.6, cap: 0.05 * MB, res: '720p' },
    { name: 'Show 480p x264-LIGHT', sizeGB: 0.2, cap: 2 * MB, res: '480p' }, // only a low quality is fast
  ]);
  await s.start({ refreshGapMs: 0 });
  const first = await s.open('tt21:4:10');
  assert.match(first.rows[0].name, /🔄 ~\d+ s/, 'no warning before anything is known');
  await waitFor(() => s.stremioApp.refreshed.some((l) => /🐢/.test(l.rows[0].name)));
  const now = s.stremioApp.refreshed.find((l) => /🐢/.test(l.rows[0].name));
  assert.match(now.rows[0].name, /^ℹ️ Info\n🐢 slow sources/);
  assert.equal(now.rows[0].title, 'Finding a good one may take a few minutes · this list updates by itself');
  s.stremioApp.page = null;
  await s.finished('tt21:4:10');
}, { connected: true }));

test('the next episode of a show with slow sources warns from the start', withScenario(async (s) => {
  const files = () => [
    { name: 'Show 1080p BluRay x265-CRAWL', sizeGB: 1.0, cap: 0.15 * MB },
    { name: 'Show 720p x264-CRAWL2', sizeGB: 0.4, cap: 0.05 * MB, res: '720p' },
  ];
  s.title('tt22:4:10', files());
  s.title('tt22:4:11', files());
  await s.start();
  await s.open('tt22:4:10');
  await waitFor(() => s.logs.some((l) => l.type === 'session')); // nothing fast enough: over after round 1
  s.stremioApp.page = null;
  await s.finished('tt22:4:10');
  const next = await s.open('tt22:4:11');
  assert.match(next.rows[0].name, /^ℹ️ Info\n🐢 slow sources/);
  s.stremioApp.page = null;
  await s.finished('tt22:4:11');
}, { connected: true }));

test('the longer rounds stop when you leave the title', withScenario(async (s) => {
  s.title('tt18:4:10', [
    { name: 'Show 1080p BluRay x265-NEVERFAST', sizeGB: 1.0, cap: 0.5 * MB }, // 1.3x its need: never "plays smoothly"
    { name: 'Show 720p x264-LIGHT', sizeGB: 0.4, cap: 1 * MB, res: '720p' },
  ]);
  await s.start();
  await s.open('tt18:4:10');
  await waitFor(() => s.logs.some((l) => l.type === 'round'));
  s.stremioApp.page = null; // back to Stremio's home
  const t = await s.finished('tt18:4:10');
  assert.equal(t.reason, 'you left the title');
}, { connected: true }));

test('without the Stremio app (no refresh possible), testing ends after one round as before', withScenario(async (s) => {
  s.title('tt19:4:10', [
    { name: 'Show 1080p BluRay x265-NEVERFAST', sizeGB: 1.0, cap: 0.5 * MB },
    { name: 'Show 720p x264-LIGHT', sizeGB: 0.4, cap: 1 * MB, res: '720p' },
  ]);
  await s.start();
  await s.open('tt19:4:10');
  const t = await s.finished('tt19:4:10');
  assert.ok(!s.logs.some((l) => l.type === 'round'));
  assert.match(t.reason, /best quality confirmed|all worthwhile sources tested/);
}));

test('an implausible runtime from Cinemeta ("1 min") is ignored instead of making every file look too slow', withScenario(async (s) => {
  s.addons.runtimeMin = 1;
  s.title('tt16:4:10', [{ name: 'Show S04E10 1080p WEB-DL', sizeGB: 1.14, cap: 3 * MB }]);
  await s.start();
  const list = await s.open('tt16:4:10');
  assert.match(list.pick.title.split('\n')[2], /needs 0\.4 ·/); // 1.14 GB over a typical 45-min episode
  assert.match(list.pick.title, /^✅/);
}));

test('answers as soon as the best quality is confirmed, well before the deadline', withScenario(async (s) => {
  s.title('tt4:1:1', [{ name: 'Show 1080p WEB-DL H264-FAST', sizeGB: 1.3, cap: 4 * MB }]);
  await s.start();
  const list = await s.open('tt4:1:1');
  assert.ok(list.ms < 3000, `answered after ${list.ms} ms (deadline 8000)`);
  assert.match(list.pick.title, /^✅/);
}));

test('a torrent measured for one episode is not re-tested for another (season pack)', withScenario(async (s) => {
  const [pack] = s.title('tt5:1:1', [{ name: 'Show S01 1080p WEB-DL H264-PACK', sizeGB: 1.3, cap: 4 * MB }]);
  s.title('tt5:1:2', [{ ...pack }]);
  await s.start();
  await s.open('tt5:1:1');
  const second = await s.open('tt5:1:2');
  assert.ok(second.ms < 500, `answered after ${second.ms} ms`);
  assert.match(second.pick.title.split('\n')[2], /, \d+ min ago\)/);
}));

test('stops testing when playback starts and does not remove the torrent being played', withScenario(async (s) => {
  s.title('tt6:1:1', [
    { name: 'Show 1080p WEB-DL H264-A', sizeGB: 2.6, cap: 1.3 * MB },
    { name: 'Show 1080p x265-B', sizeGB: 0.7, cap: 0.5 * MB },
  ]);
  await s.start({ firstAnswerMs: 200 });
  await s.open('tt6:1:1');
  const removedBefore = s.stremio.removed.length;
  s.playback.active = true;
  const t = await s.finished('tt6:1:1');
  await new Promise((r) => setTimeout(r, 3300));
  assert.equal(t.reason, 'you started playing');
  assert.equal(s.stremio.removed.length, removedBefore);
}));

test('a test cut short by opening another title starts again when the title is reopened', withScenario(async (s) => {
  // Four "might pause" files keep the first test busy for a while.
  s.title('tt7:1:1', ['A', 'B', 'C', 'D'].map((x) => ({ name: `Show 1080p x265-${x}`, sizeGB: 0.7, cap: 0.32 * MB })));
  s.title('tt7:1:2', [{ name: 'Show 1080p x265-E', sizeGB: 0.7, cap: 2 * MB }]);
  await s.start({ firstAnswerMs: 150 });
  await s.open('tt7:1:1');
  assert.equal(s.logged('session', 'tt7:1:1').length, 0, 'still testing');
  await s.open('tt7:1:2');
  assert.equal(s.logged('session', 'tt7:1:1').at(-1)?.reason, 'you opened another title');
  await s.open('tt7:1:1');
  assert.equal(s.logged('request', 'tt7:1:1').length, 2, 'tested again');
}));

test('a file whose data arrived too late for a full estimate still gets a verdict instead of "Testing…"', withScenario(async (s) => {
  s.title('tt9:1:1', [
    { name: 'Show 1080p x265-FAST', sizeGB: 0.7, cap: 0.4 * MB },
    { name: 'Show 720p x264-LATE', sizeGB: 0.4, cap: 0.1 * MB, res: '720p', delayMs: 330 },
  ]);
  await s.start({ soloGiveUpRatio: 0 });
  await s.open('tt9:1:1');
  await s.finished('tt9:1:1');
  const list = await s.open('tt9:1:1');
  assert.doesNotMatch(list.verdict('Show 720p x264-LATE'), /Testing/);
}));

test('swarms that are all slow to start (big season packs) are still tested alone instead of written off', withScenario(async (s) => {
  s.title('tt10:5:14', [
    { name: 'Show S01-S05 1080p BluRay x265-PACK', sizeGB: 1.9, cap: 2 * MB, delayMs: 900 },
    { name: 'Show S05 1080p WEB-DL H264-PACK2', sizeGB: 2.8, cap: 0.6 * MB, delayMs: 900 },
  ]);
  await s.start({ parallelSec: 0.3, parallelMaxSec: 0.5, deadSeconds: 1.5 });
  await s.open('tt10:5:14');
  await s.finished('tt10:5:14');
  const list = await s.open('tt10:5:14');
  assert.match(list.pick.title, /^✅[^\n]*\nShow S01-S05 1080p BluRay x265-PACK/);
}));

test('a sample or extra that Torrentio matched from a season pack is never the pick', withScenario(async (s) => {
  s.title('tt11:8:3', [
    { name: 'Show Season 08 + Featurettes 1080p BluRay x265', file: 'Histories & Lore - 03.mkv', sizeGB: 0.03, cap: 3 * MB },
    { name: 'Show S08 1080p WEB-DL x265 SAMPLEPACK', file: 'Show.S08E03.sample.mkv', sizeGB: 0.9, cap: 3 * MB },
    { name: 'Show S08E03 1080p x265-REAL', sizeGB: 1.2, cap: 2 * MB },
  ]);
  await s.start();
  const list = await s.open('tt11:8:3');
  assert.match(list.pick.title, /REAL/);
  assert.match(list.files.at(-1).title, /^⚠️ Probably not this video/);
  assert.match(list.files.at(-2).title, /^⚠️ Probably not this video/);
}));

test('never asks Stremio to remove the same torrent twice (a double remove crashes its streaming server)', withScenario(async (s) => {
  s.title('tt12:1:1', ['A', 'B', 'C', 'D', 'E', 'F', 'G'].map((x, i) => ({ name: `Show 1080p x265-${x}`, sizeGB: 0.7 + i / 10, cap: (0.3 + i / 10) * MB })));
  await s.start({ firstAnswerMs: 200 });
  await s.open('tt12:1:1');
  await s.finished('tt12:1:1');
  await new Promise((r) => setTimeout(r, 3300)); // delayed clean-up after the test
  const count = (list) => list.reduce((m, h) => m.set(h, (m.get(h) || 0) + 1), new Map());
  const created = count(s.stremio.created);
  for (const [hash, n] of count(s.stremio.removed)) assert.ok(n <= (created.get(hash) || 0), `${hash} removed ${n}x, created ${created.get(hash) || 0}x`);
}));

class Quality {
  static score(f) {
    const cfg = { maxHeight: 1080, visibleMbpsAt1080: 8 };
    return qualityScore({ res: f.res, codec: f.codec, source: f.source || 'webdl', required: (f.mbps * 1e6) / 8 }, cfg);
  }
}

test('quality: a bitrate-starved 1080p file ranks below a well-fed 720p file', () => {
  assert.ok(Quality.score({ res: 1080, codec: 'av1', mbps: 0.9 }) < Quality.score({ res: 720, codec: 'h264', mbps: 4 }));
});

test('quality: among 1080p files the better-fed one wins, and codec efficiency counts', () => {
  assert.ok(Quality.score({ res: 1080, codec: 'h264', mbps: 8 }) > Quality.score({ res: 1080, codec: 'h264', mbps: 3 }));
  assert.ok(Quality.score({ res: 1080, codec: 'hevc', mbps: 3 }) > Quality.score({ res: 1080, codec: 'h264', mbps: 3 }));
});

test('quality: resolution above the screen gives no extra credit', () => {
  assert.equal(Quality.score({ res: 2160, codec: 'h264', mbps: 40 }), Quality.score({ res: 1080, codec: 'h264', mbps: 40 }));
});

test('speed estimate: averages the last 3 s, but uses the lowest when speed is falling', () => {
  assert.equal(lowerBound([1, 2, 3, 3, 3]), 3);
  assert.equal(lowerBound([10, 9, 4, 3, 2]), 2);
  assert.equal(lowerBound([5, 5]), null);
});

test('a title you leave while its sources are still loading never starts downloading', withScenario(async (s) => {
  const left = s.title('tt20:1:1', [{ name: 'Show 1080p x265-LEFT', sizeGB: 0.7, cap: 2 * MB }], { torrentioMs: 300 });
  s.title('tt20:1:2', [{ name: 'Show 1080p x265-NEXT', sizeGB: 0.7, cap: 2 * MB }]);
  await s.start();
  s.open('tt20:1:1');
  await new Promise((r) => setTimeout(r, 50));
  await s.open('tt20:1:2');
  await new Promise((r) => setTimeout(r, 600));
  assert.ok(!s.stremio.created.includes(left[0].hash));
}));

test('opening another title stops the warm download of the previous pick', withScenario(async (s) => {
  const first = s.title('tt21:1:1', [{ name: 'Show 1080p x265-WARM', sizeGB: 0.7, cap: 2 * MB }]);
  s.title('tt21:1:2', [{ name: 'Show 1080p x265-NEXT', sizeGB: 0.7, cap: 2 * MB }]);
  await s.start({ warmSeconds: 30 });
  await s.open('tt21:1:1');
  await s.finished('tt21:1:1');
  assert.deepEqual(s.reading(first), ['Show 1080p x265-WARM']);
  await s.open('tt21:1:2');
  await waitFor(() => s.reading(first).length === 0);
}));

test('a file needing more than the line has delivered so far is still tested, last', withScenario(async (s) => {
  s.title('tt22:1:1', [
    { name: 'Show 1080p BluRay x264-HUGE', sizeGB: 4, cap: 4 * MB, delayMs: 900 }, // silent in step 1, fast later
    { name: 'Show 720p x264-SMALL', sizeGB: 0.4, cap: 0.5 * MB, res: '720p' },
  ]);
  await s.start({ deadSeconds: 1.5, sessionMaxSec: 20 });
  await s.open('tt22:1:1');
  const t = await s.finished('tt22:1:1');
  assert.equal(t.reason, 'best quality confirmed');
  const list = await s.open('tt22:1:1');
  assert.match(list.pick.title, /HUGE/);
}, { connected: true }));

test('a refresh the app did not answer is tried again', withScenario(async (s) => {
  s.title('tt23:1:1', [{ name: 'Show 1080p x265-A', sizeGB: 0.7, cap: 2 * MB }]);
  await s.start();
  s.stremioApp.failNext(1);
  await s.open('tt23:1:1');
  await waitFor(() => s.stremioApp.refreshed.length > 0);
}, { connected: true }));

test('when the open Stremio app can no longer be refreshed, the list says so first', withScenario(async (s) => {
  s.title('tt24:1:1', [{ name: 'Show 1080p x265-A', sizeGB: 0.7, cap: 2 * MB }]);
  await s.start();
  s.stremioApp.off = 'restart Stremio';
  const list = await s.open('tt24:1:1');
  assert.match(list.rows[0].name, /no auto-update/);
  assert.match(list.pick.title, /x265-A/);
}));

// What a web page you happen to have open could do with FastPick (a different origin than FastPick's own).
class WebPage {
  constructor(port, origin = 'https://some-site.example') { Object.assign(this, { port, origin }); }

  readLog() { return fetch(`http://127.0.0.1:${this.port}/log`, { headers: { Origin: this.origin } }); }

  saveSettings(values) {
    return fetch(`http://127.0.0.1:${this.port}/configure`, { method: 'POST', headers: { Origin: this.origin }, body: new URLSearchParams(values) });
  }

  // DNS rebinding: the site's own domain name pointed at this PC.
  viaOwnDomain(path) {
    return new Promise((resolve) => http.get({ host: '127.0.0.1', port: this.port, path, headers: { Host: 'some-site.example' } }, (r) => { r.resume(); resolve(r.statusCode); }));
  }
}

test('a web page cannot read what you watch or change the settings; Stremio still reads the lists', withScenario(async (s) => {
  s.title('tt27:1:1', [{ name: 'Show 1080p x265-A', sizeGB: 0.7, cap: 2 * MB }]);
  await s.start();
  await s.configure({ audioLang: 'pt', audioMode: 'mark' });
  const page = new WebPage(s.port);
  assert.equal((await page.readLog()).headers.get('access-control-allow-origin'), null);
  assert.equal((await page.saveSettings({ audioLang: 'en', audioMode: 'only' })).status, 403);
  assert.match(await fetch(`http://127.0.0.1:${s.port}/configure`).then((r) => r.text()), /<option value="pt"[^>]* selected>/);
  assert.equal(await page.viaOwnDomain('/log'), 403);
  // a page cannot make FastPick download torrents; Stremio's page (web.stremio.com) can
  assert.equal((await fetch(`http://127.0.0.1:${s.port}/stream/series/tt27%3A1%3A1.json`, { headers: { Origin: page.origin } })).status, 403);
  const list = await fetch(`http://127.0.0.1:${s.port}/stream/series/tt27%3A1%3A1.json`, { headers: { Origin: 'https://web.stremio.com' } });
  assert.equal(list.headers.get('access-control-allow-origin'), '*');
  assert.equal((await list.json()).streams.length, 1);
  assert.equal(s.stremio.created.length, 1, 'only the request from Stremio started a download');
}));

test('a better file that was not in the first step is tested before a lighter one is confirmed', withScenario(async (s) => {
  // A 0.6 MB/s line: sharing it in step 1, LIGHT only "might pause"; alone it plays, and so does MID (better codec).
  s.title('tt28:1:1', [
    { name: 'Show 1080p BluRay x264-TOP', sizeGB: 2.6, cap: 0.2 * MB },   // in step 1, too slow
    { name: 'Show 1080p BluRay x265-MID', sizeGB: 0.6, cap: 3 * MB },     // not in step 1
    { name: 'Show 1080p WEB-DL x264-LIGHT', sizeGB: 0.5, cap: 0.5 * MB }, // in step 1 (the lightest)
  ]);
  await s.start({ probeBest: 1, probeLight: 1 });
  await s.open('tt28:1:1');
  await s.finished('tt28:1:1');
  const list = await s.open('tt28:1:1');
  assert.match(list.pick.title, /MID/);
}, { lineCap: 0.6 * MB }));

test('audio "show only those": a source whose title says "Dublado" but whose file has no Portuguese is hidden once checked', withScenario(async (s) => {
  s.title('tt29:1:1', [
    { name: 'Show 1080p WEB-DL Dublado-FAKE', sizeGB: 2.6, cap: 3 * MB, audio: ['eng'] },
    { name: 'Show 720p Dublado-REAL', sizeGB: 0.5, cap: 2 * MB, res: '720p', audio: ['por'] },
  ]);
  await s.start();
  await s.configure({ audioLang: 'pt', audioMode: 'only' });
  await s.open('tt29:1:1');
  await s.finished('tt29:1:1');
  const list = await s.open('tt29:1:1');
  assert.deepEqual(list.files.map((r) => r.title.split('\n')[1]), ['Show 720p Dublado-REAL']);
}));

test('no ⭐ when the top source is dead', withScenario(async (s) => {
  s.title('tt30:1:1', [{ name: 'Show 1080p x265-DEAD', sizeGB: 0.7, cap: 0 }, { name: 'Show 720p x264-DEAD2', sizeGB: 0.4, cap: 0, res: '720p' }]);
  await s.start();
  await s.open('tt30:1:1');
  await s.finished('tt30:1:1');
  const list = await s.open('tt30:1:1');
  assert.ok(list.files.every((r) => !r.name.includes('⭐')));
}));

test('reads every torrent add-on chosen on the Configure page, in either common format, without duplicates', withScenario(async (s) => {
  const other = await new FakeAddons().start();
  try {
    const [shared] = s.title('tt31:1:1', [{ name: 'Show 720p x264-TIO', sizeGB: 0.4, cap: 1 * MB, res: '720p' }]);
    s.stremio.addSwarm(hashOf(999), { cap: 3 * MB });
    other.setStreams('tt31:1:1', [{ ...shared }, { name: 'Show 1080p x265-OTHER', sizeGB: 0.7, hash: hashOf(999), plain: true }]);
    await s.start();
    await s.configure({ audioLang: '', audioMode: 'prefer', sources: `${s.addons.url}/manifest.json\n${other.url}` });
    const list = await s.open('tt31:1:1');
    assert.deepEqual(list.files.map((r) => r.title.split('\n')[1]).sort(), ['Show 1080p x265-OTHER', 'Show 720p x264-TIO']);
    assert.match(list.pick.title, /^✅[^\n]*\nShow 1080p x265-OTHER\n[^\n]*💾/);
  } finally { await other.stop(); }
}));
