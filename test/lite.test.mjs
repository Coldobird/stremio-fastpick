// FastPick Lite against fake torrent add-ons and Cinemeta (no internet needed).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { LiteApp } from '../lite/app.mjs';
import { encodeSettings } from '../lite/settings.mjs';
import { DEFAULTS } from '../lite/config.mjs';
import { FakeAddons } from './fakes.mjs';

const hashOf = (n) => n.toString(16).padStart(40, '0');

// One or more torrent add-ons and FastPick Lite reading them, as a Stremio app would.
class LiteScenario {
  constructor() { this.addons = [new FakeAddons(), new FakeAddons()]; this.nextHash = 1; this.logs = []; }

  // file: { name, sizeGB, seeders, res, flags }; addon: which fake add-on lists it.
  title(id, files, addon = 0) {
    for (const f of files) f.hash ??= hashOf(this.nextHash++);
    this.addons[addon].setStreams(id, files);
    return files;
  }

  async start() {
    for (const a of this.addons) await a.start();
    this.app = new LiteApp({ cfg: { ...DEFAULTS, cinemetaUrl: this.addons[0].url, trackers: [] }, log: (o) => this.logs.push(o), allowHttpSources: true });
    this.base = `http://127.0.0.1:${await this.app.listen(0)}`;
    return this;
  }

  // The address Stremio installs for these settings (undefined: the blank add-on from the catalog).
  installed(settings) {
    return settings ? `${this.base}/${encodeSettings({ sources: [this.addons[0].url], ...settings })}` : this.base;
  }

  async open(id, settings, type = 'series') {
    const body = await fetch(`${this.installed(settings)}/stream/${type}/${encodeURIComponent(id)}.json`).then((r) => r.json());
    return new LiteList(body.streams);
  }

  async stop() { await this.app.close(); for (const a of this.addons) await a.stop(); }
}

class LiteList {
  constructor(rows) { this.rows = rows; }
  get pick() { return this.rows[0]; }
  names() { return this.rows.map((r) => r.title.split('\n')[1]); }
  verdict(name) { return this.rows.find((r) => r.title.split('\n')[1] === name).title.split('\n')[0]; }
}

const withLite = (fn) => async () => { const s = new LiteScenario(); try { await fn(s); } finally { await s.stop(); } };

test('lite: the best quality that fits your speed and has people sharing it goes first', withLite(async (s) => {
  s.title('tt1:1:1', [
    { name: 'Show 1080p BluRay x264-HUGE', sizeGB: 8, seeders: 200 },   // needs ~3 MB/s
    { name: 'Show 1080p WEB-DL x265-FIT', sizeGB: 1, seeders: 50 },     // needs ~0.4 MB/s
    { name: 'Show 720p x264-SMALL', sizeGB: 0.5, seeders: 80, res: '720p' },
  ]);
  await s.start();
  const list = await s.open('tt1:1:1', { speed: 20 }); // 2.5 MB/s
  assert.equal(list.names()[0], 'Show 1080p WEB-DL x265-FIT');
  assert.match(list.pick.name, /^FastPick Lite ⭐\n1080p 🟢$/);
  assert.match(list.verdict('Show 1080p BluRay x264-HUGE'), /^🔴 Too big/);
  assert.match(list.pick.title.split('\n')[2], /^needs 0\.4 MB\/s · you have 2\.4 · 💾 1 GB · 👤 50$/);
}));

test('lite: a source few people share is not called smooth, and one nobody shares goes last', withLite(async (s) => {
  s.title('tt2:1:1', [
    { name: 'Show 1080p x265-LONELY', sizeGB: 1, seeders: 1 },
    { name: 'Show 1080p x265-NOBODY', sizeGB: 1, seeders: 0 },
    { name: 'Show 720p x264-POPULAR', sizeGB: 0.5, seeders: 90, res: '720p' },
  ]);
  await s.start();
  const list = await s.open('tt2:1:1', { speed: 50 });
  assert.deepEqual(list.names(), ['Show 720p x264-POPULAR', 'Show 1080p x265-LONELY', 'Show 1080p x265-NOBODY']);
  assert.match(list.verdict('Show 1080p x265-LONELY'), /^🔴 Few people sharing/);
  assert.match(list.verdict('Show 1080p x265-NOBODY'), /^❌ Nobody is sharing/);
}));

test('lite: sources from several torrent add-ons are combined, without duplicates', withLite(async (s) => {
  const [shared] = s.title('tt3:1:1', [{ name: 'Show 1080p x265-A', sizeGB: 1, seeders: 30 }], 0);
  s.title('tt3:1:1', [{ ...shared }, { name: 'Show 720p x264-B', sizeGB: 0.5, seeders: 30, res: '720p' }], 1);
  await s.start();
  const list = await s.open('tt3:1:1', { speed: 50, sources: [s.addons[0].url, s.addons[1].url] });
  assert.deepEqual(list.names().sort(), ['Show 1080p x265-A', 'Show 720p x264-B']);
}));

test('lite: installed blank from the catalog, it still lists sources and asks for your speed', withLite(async (s) => {
  await s.start();
  const manifest = await fetch(`${s.base}/manifest.json`).then((r) => r.json());
  assert.equal(manifest.behaviorHints.configurationRequired, false);
  assert.match(manifest.description, /github\.com\/Coldobird\/stremio-fastpick/);
  const page = await fetch(`${s.base}/configure`).then((r) => r.text());
  assert.match(page, /Install in Stremio/);
}));

test('lite: without a speed, sources with many people sharing go first and the row asks for your speed', withLite(async (s) => {
  s.title('tt4:1:1', [
    { name: 'Show 1080p x265-FEW', sizeGB: 1, seeders: 2 },
    { name: 'Show 1080p x265-MANY', sizeGB: 1, seeders: 40 },
  ]);
  await s.start();
  const list = await s.open('tt4:1:1', {});
  assert.equal(list.names()[0], 'Show 1080p x265-MANY');
  assert.match(list.pick.title, /^⚪ Set your internet speed in Configure/);
}));

test('lite: sources whose title shows your audio language go first', withLite(async (s) => {
  s.title('tt5:1:1', [
    { name: 'Show 1080p x265-ORIGINAL', sizeGB: 1, seeders: 50 },
    { name: 'Show 720p Dublado-DUB', sizeGB: 0.5, seeders: 50, res: '720p' },
  ]);
  await s.start();
  const list = await s.open('tt5:1:1', { speed: 50, lang: 'pt' });
  assert.equal(list.names()[0], 'Show 720p Dublado-DUB');
  assert.match(list.pick.name, /🗣️PT\?$/);
}));

test('lite: files above your screen are left out', withLite(async (s) => {
  s.title('tt6:1:1', [
    { name: 'Show 2160p x265-UHD', sizeGB: 4, seeders: 50, res: '2160p' },
    { name: 'Show 1080p x265-HD', sizeGB: 1, seeders: 50 },
  ]);
  await s.start();
  const list = await s.open('tt6:1:1', { speed: 100, maxHeight: 1080 });
  assert.deepEqual(list.names(), ['Show 1080p x265-HD']);
}));
