// One speed test for one opened title.
//
//  1. parallel (parallelSec): the best-quality and the lightest files download at the same time. They share your
//     line, so each speed is only a floor; this step finds dead/weak swarms and gets peers connected.
//  2. solo: in quality order, each plausible file downloads ALONE (every other test torrent removed) until it is
//     confirmed at >= margin x the speed playback needs. The first one confirmed is the best quality that won't buffer.
// Torrents measured alone in the last speedCacheMs are not re-tested, so reopening a title answers instantly.
// The answer goes out when the best is confirmed or at firstAnswerMs; testing continues in the background. When the
// list can be refreshed in the Stremio app (answerEarly), it goes out as soon as the sources are known.
import { parseCandidate, qualityScore, looksLikeWrongFile } from './quality.mjs';
import { lowerBound, Run } from './speed.mjs';

const KIND_ORDER = { safe: 0, border: 1, wait: 1, slow: 1, testing: 2, untested: 3, nopeers: 4, dead: 5, wrongfile: 6 };
// Reasons that leave the result incomplete: reopening the title starts a fresh test.
const INCOMPLETE = new Set(['you opened another title', 'Stremio streaming server stopped']);
const avg = (xs) => xs.reduce((a, b) => a + b, 0) / Math.max(1, xs.length);
// Still speeding up: the last 3 readings average 15% above the 3 before.
const rising = (speeds) => speeds.length >= 6 && avg(speeds.slice(-3)) > 1.15 * avg(speeds.slice(-6, -3));
const WATCH_CHECK_MS = 5000; // how often to ask Stremio whether the title's page is still open

export class SpeedTest {
  // watched(): whether Stremio still shows this title's page (true/false), or null when it cannot tell.
  // slowBefore: this show's sources were slow last time.
  constructor({ type, id, cfg, stremio, sources, log, playback, warm, predictions, speedCache, line, onUpdate, audio, answerEarly, watched, slowBefore }) {
    Object.assign(this, { type, id, cfg, stremio, sources, log, playback, warm, predictions, speedCache, line, onUpdate, audio, answerEarly, watched, slowBefore });
    Object.assign(this, { created: Date.now(), testers: new Map(), running: true, answered: false, phase: 'starting', lineCap: 0, current: null, round: 1, watching: null });
    this.firstAnswer = new Promise((resolve) => (this.answer = resolve));
    this.init().catch((e) => { this.error = String(e); this.log({ type: 'error', id, err: this.error }); this.finish('error'); });
  }

  get incomplete() { return !this.running && (INCOMPLETE.has(this.stopReason) || !!this.error); }

  async init() {
    const [streams, runtime] = await Promise.all([this.sources.streams(this.type, this.id), this.sources.runtimeSec(this.type, this.id)]);
    if (!this.running) return; // cancelled while the sources loaded (you opened another title)
    this.tio = streams;
    this.cands = this.audio.filter(streams.filter((s) => s.infoHash).map(parseCandidate).filter((c) => !this.cfg.maxHeight || c.res <= this.cfg.maxHeight));
    if (!this.cands.length) return this.finish('no sources');
    this.serverUp = await this.stremio.isUp();
    if (!this.running) return;
    if (!this.serverUp) { this.log({ type: 'error', id: this.id, err: 'stremio streaming server not reachable' }); return this.finish('Stremio streaming server stopped'); }

    this.runtime = runtime || (this.type === 'movie' ? 110 * 60 : 45 * 60);
    for (const c of this.cands) {
      c.required = c.size ? c.size / this.runtime : (this.cfg.assumeMbps * 1e6) / 8; // bytes per second playback needs
      c.baseQ = qualityScore(c, this.cfg);
      // The audio language (settings) can move a source up or down while the test runs, as probes come back.
      Object.defineProperty(c, 'q', { get: () => c.baseQ + this.audio.bonus(c), enumerable: true });
      c.wrongFile = looksLikeWrongFile(c, this.runtime);
    }
    this.ranked = [...this.cands].sort((a, b) => b.q - a.q);
    // Live seeder counts are for display; testing starts right away instead of waiting for the trackers.
    this.sources.liveSeeders(this.cands.map((c) => c.hash))
      .then((live) => { for (const c of this.cands) c.live = live[c.hash]; }).catch(() => {});

    for (const c of this.ranked) {
      const hit = this.speedCache.get(c.hash);
      if (hit) this.testers.set(c.hash, { c, cached: hit, par: null, solo: null, ac: null, peers: null });
    }
    const real = this.ranked.filter((c) => !c.wrongFile);
    const seeded = real.filter((c) => c.seeders !== 0); // the add-on's count: 0 = nobody seeding, null = not given
    this.alive = seeded.length ? seeded : real;
    this.probeStart = Date.now();
    if (this.bestConfirmed()) return this.finish('best quality confirmed (measured earlier)');
    const untested = this.alive.filter((c) => !this.testers.has(c.hash));
    const light = untested.filter((c) => c.res === untested[0]?.res).sort((a, b) => a.required - b.required);
    const first = [...new Set([...untested.slice(0, this.cfg.probeBest), ...light.slice(0, this.cfg.probeLight)])];

    this.phase = 'parallel';
    for (const c of first) this.testers.set(c.hash, { c, cached: null, par: new Run(), solo: null, ac: this.stremio.openReader(c.hash, c.idx), peers: 0 });
    this.timer = setInterval(() => this.tick(), this.cfg.tickMs);
    if (!first.length) this.startSolo();
    if (this.answerEarly) this.sendAnswer(); // the list (in quality order, "still testing") is refreshed when done
  }

  // The solo run that speaks for a file: a re-test (later round) once it has measured as long as the previous one.
  soloRun(st) {
    const { solo, lastSolo } = st;
    if (!solo || !lastSolo) return solo || lastSolo;
    return solo.done || solo.speeds.length >= lastSolo.speeds.length ? solo : lastSolo;
  }

  verdict(st) {
    if (!st) return { kind: 'untested' };
    const solo = this.soloRun(st);
    let lb = null, alone = false;
    if (solo && solo.speeds.length >= this.cfg.minSamples) { lb = lowerBound(solo.speeds, this.cfg.minSamples); alone = true; }
    else if (st.cached) { lb = st.cached.lb; alone = st.cached.alone; }
    else if (st.par?.firstDl) lb = lowerBound(st.par.speeds, this.cfg.minSamples);
    const finished = solo ? solo.done : st.par?.done;
    const few = (solo?.speeds.length ? solo : st.par)?.speeds || [];
    if (lb === null && finished && few.length) { // data arrived too late for a full estimate: use what there is
      lb = few.reduce((a, b) => a + b, 0) / few.length;
      alone = !!solo?.speeds.length;
    }
    if (lb === null) {
      const run = solo || st.par;
      const silent = run && (run.done || run.silentFor(this.cfg.deadSeconds * 1000));
      return { kind: silent && !st.par?.firstDl ? 'dead' : 'testing' };
    }
    const ratio = lb / st.c.required;
    if (ratio >= this.cfg.margin) return { kind: 'safe', lb, ratio, alone };
    if (ratio >= 1) return { kind: 'border', lb, ratio, alone };
    const wait = this.runtime * (st.c.required / Math.max(lb, 1) - 1);
    return { kind: wait > this.runtime / 3 ? 'slow' : 'wait', lb, ratio, alone, wait };
  }

  // All candidates, best first: confirmed-safe by quality, then measured by speed ratio, then the rest by quality.
  items() {
    if (!this.ranked) return [];
    const items = this.ranked.map((c) => {
      const st = this.testers.get(c.hash);
      const v = c.wrongFile ? { kind: 'wrongfile' } : c.live && c.live.s === 0 && !st ? { kind: 'nopeers' } : this.verdict(st);
      return { c, st, v };
    });
    return items.sort((a, b) => KIND_ORDER[a.v.kind] - KIND_ORDER[b.v.kind]
      || (KIND_ORDER[a.v.kind] === 1 ? b.v.ratio - a.v.ratio : b.c.q - a.c.q));
  }

  // With an audio language set, only files tested alone (when their audio is checked) or measured earlier count.
  bestSafeQ() {
    const counts = (t) => this.verdict(t).kind === 'safe' && (!this.audio.ranks || this.soloRun(t)?.done || t.cached);
    return Math.max(-Infinity, ...[...this.testers.values()].filter(counts).map((t) => t.c.q));
  }

  // Every file of higher quality than the best confirmed-safe one is already settled (dead or measured alone).
  bestConfirmed() {
    const best = this.bestSafeQ();
    const settled = (st) => st && (st.cached || this.soloRun(st)?.done || this.verdict(st).kind === 'dead');
    return best > -Infinity && !this.alive.some((c) => c.q > best && !settled(this.testers.get(c.hash)));
  }

  // Keep testing in longer rounds while you are still on the title's page in Stremio (the list there can be
  // refreshed) and nothing plays: slow swarms (old series) need minutes to reach their speed.
  get keepsGoing() { return this.answerEarly && this.watching === true; }

  // For the show's history once the test is over: true (slow), false (a good source was found quickly), or null
  // (stopped before it could tell).
  get wasSlow() {
    if (this.round > 1 || this.looksSlow) return true;
    return this.bestSafeQ() > -Infinity ? false : null;
  }

  // Bad sources: slow last time for this show, nothing fast enough in step 1, or a longer round was needed.
  get slowSources() { return this.running && (this.slowBefore || this.looksSlow || this.round > 1); }
  get maxSec() { return this.keepsGoing ? this.cfg.longTestMaxSec : this.cfg.sessionMaxSec; }

  async tick() {
    if (!this.running || this.busy) return;
    this.busy = true;
    try {
      if (this.playback.active) return this.finish('you started playing');
      if (Date.now() - (this.watchedAt || 0) >= WATCH_CHECK_MS) { this.watchedAt = Date.now(); this.watching = await this.watched(); }
      if (!this.running) return;
      if (this.round > 1 && this.watching === false) return this.finish('you left the title');
      if (Date.now() - this.probeStart > this.maxSec * 1000) return this.finish('time limit');
      if (this.phase === 'parallel') await this.tickParallel();
      else if (this.phase === 'solo') await this.tickSolo();
      if (this.running && Date.now() - this.created >= this.cfg.firstAnswerMs) this.sendAnswer();
    } finally { this.busy = false; }
    if (this.running) this.onUpdate(this);
  }

  async tickParallel() {
    const sts = [...this.testers.values()].filter((st) => st.par && !st.par.done);
    const stats = await Promise.all(sts.map((st) => this.stremio.stats(st.c.hash, st.c.idx)));
    if (!this.running) return;
    if (stats.every((s) => s === null) && !(await this.stremio.isUp())) return this.finish('Stremio streaming server stopped');
    sts.forEach((st, i) => { st.par.record(stats[i]); st.peers = stats[i]?.peers ?? st.peers; });
    this.lineCap = Math.max(this.lineCap, sts.reduce((a, st) => a + (st.par.speeds.at(-1) || 0), 0));
    this.line.observe(this.lineCap);
    // With an audio language set, the pick is only confirmed alone, where its audio tracks are checked.
    if (!this.audio.ranks && this.bestConfirmed()) return this.finish('best quality confirmed');
    // Peers take 3-8 s to connect: wait until every file that sends data has enough readings (files still silent
    // after parallelSec get a solo test later), but never longer than parallelMaxSec.
    const elapsed = Date.now() - this.probeStart;
    const ready = sts.every((st) => st.par.speeds.length >= this.cfg.minSamples + 1 || (!st.par.firstDl && elapsed >= this.cfg.parallelSec * 1000));
    if ((ready && elapsed >= this.cfg.parallelSec * 1000) || elapsed >= this.cfg.parallelMaxSec * 1000) this.startSolo();
  }

  async tickSolo() {
    const st = this.current;
    const stats = await this.stremio.stats(st.c.hash, st.c.idx);
    if (!this.running) return;
    if (stats === null && !(await this.stremio.isUp())) return this.finish('Stremio streaming server stopped');
    st.solo.record(stats);
    st.peers = stats?.peers ?? st.peers;
    const n = st.solo.speeds.length;
    const lb = lowerBound(st.solo.speeds, this.cfg.minSamples);
    const ratio = lb === null ? 0 : lb / st.c.required;
    // Probed only while alone (a probe delays the torrent's removal, and parallel files are removed right after
    // step 1) and only once it is at least half as fast as it needs: on a trickle, ffprobe takes minutes.
    if (st.solo.firstDl && ratio >= 0.5) this.audio.probe(st.c);
    // Three readings confirm a file only when it is clearly fast (1.5x the margin); a closer call needs twice as many,
    // so a short burst does not earn "Plays smoothly".
    const enough = n >= this.cfg.soloMinSamples * (ratio >= 1.5 * this.cfg.margin ? 1 : 2);
    if (enough && ratio >= this.cfg.margin) {
      if (this.audio.ranks && this.audio.probing(st.c)) return; // fast enough: wait for its audio check
      st.solo.done = true;
      // Fast enough, but its audio check showed it lacks the chosen language: keep looking for one that has it.
      if (st.c.q < st.c.baseQ) return this.nextSolo();
      // A better file still waiting for its turn alone (it started late in step 1, or was not in it) is tried first.
      // While testing goes on, better (slower-starting) files get more rounds; else this is the best that plays.
      const betterWaiting = this.soloQueue.some((c) => c.q > st.c.q);
      if (!betterWaiting && (!this.keepsGoing || !this.alive.some((c) => c.q > st.c.q && this.reachable(c)))) return this.finish('best quality confirmed');
      return this.nextSolo();
    }
    // Round 1 gives each file soloMaxSamples ticks alone, later rounds 3x, 6x, 12x that (up to soloMaxRoundSec):
    // a West Wing pack took ~50 s to reach the speed it needed. A file still speeding up is never given up on early.
    const window = Math.min(this.cfg.soloMaxSamples * (this.round === 1 ? 1 : 3 * 2 ** (this.round - 2)),
      this.cfg.soloMaxRoundSec / (this.cfg.tickMs / 1000));
    const giveUp = !rising(st.solo.speeds) && (this.round === 1 ? n >= this.cfg.soloMinSamples + 2 && ratio < this.cfg.soloGiveUpRatio
      : n >= window / 2 && ratio < this.cfg.soloGiveUpRatio / 2);
    const silent = st.solo.silentFor(this.cfg.deadSeconds * 1000 * this.round);
    if (silent || n >= window || giveUp) {
      st.solo.done = true;
      if (!st.solo.firstDl) st.silentRuns = (st.silentRuns || 0) + 1;
      this.nextSolo();
    }
  }

  // Another, longer round is worth it for a file never tested alone, or one that got somewhere: it reached a
  // quarter of the speed it needs, or was still speeding up. Files silent alone twice are written off.
  worthAnotherRound(c) {
    const st = this.testers.get(c.hash);
    const run = st?.solo;
    if (!run?.done) return true;
    if (!run.firstDl) return (st.silentRuns || 0) < 2;
    return Math.max(...run.speeds) >= 0.25 * c.required || rising(run.speeds);
  }

  // Next round: every file better than the best confirmed one is tested alone again, for longer.
  reachable(c) { return this.line.canReach(c.required * this.cfg.margin); }

  startRound() {
    const best = this.bestSafeQ();
    const queue = this.alive.filter((c) => c.q > best && this.reachable(c) && this.worthAnotherRound(c)).sort((a, b) => b.q - a.q);
    if (!queue.length) return this.finish(best > -Infinity ? 'best quality confirmed' : 'all worthwhile sources tested');
    this.round++;
    this.log({ type: 'round', id: this.id, round: this.round, files: queue.length });
    this.soloQueue = queue;
    this.nextSolo();
  }

  // Solo order, each group by quality: files measured in step 1 that look plausible, files that only started
  // sending late, never-tested files, files that stayed silent in step 1, then files that need more than the line
  // has delivered so far. Files below a confirmed-safe quality are skipped.
  startSolo() {
    this.phase = 'solo';
    const reachable = (c) => this.reachable(c);
    const parTesters = [...this.testers.values()].filter((st) => st.par);
    const byQ = (sts) => sts.map((st) => st.c).filter(reachable).sort((a, b) => b.q - a.q);
    const lb = (st) => lowerBound(st.par.speeds, this.cfg.minSamples);
    const measured = byQ(parTesters.filter((st) => lb(st) !== null && lb(st) * parTesters.length >= st.c.required));
    const late = byQ(parTesters.filter((st) => st.par.firstDl && lb(st) === null));
    const fresh = this.alive.filter((c) => !this.testers.has(c.hash) && reachable(c));
    const silent = byQ(parTesters.filter((st) => !st.par.firstDl));
    // Files that need more than the line has ever delivered go last: the line may simply not have been pushed yet.
    const beyond = this.alive.filter((c) => !reachable(c) && !c.wrongFile).sort((a, b) => b.q - a.q);
    this.soloQueue = [...measured, ...late, ...fresh, ...silent, ...beyond];
    // None of the best-quality files looked fast enough in step 1, even allowing for the shared line: finding a
    // good one will take a while (only lower qualities, or nothing, may play).
    if (!measured.some((c) => this.alive.indexOf(c) < this.cfg.probeBest)) this.looksSlow = true;
    for (const st of this.testers.values()) if (st.par) { st.par.done = true; st.ac?.abort(); st.ac = null; }
    this.nextSolo();
  }

  nextSolo() {
    if (!this.running) return; // never opens a download after the test stopped
    if (this.current) this.stremio.remove(this.current.c.hash);
    const best = this.bestSafeQ();
    while (this.soloQueue.length && this.soloQueue[0].q <= best) this.soloQueue.shift();
    const c = this.soloQueue.shift();
    if (!c) {
      this.current = null;
      return this.keepsGoing ? this.startRound() : this.finish('all worthwhile sources tested');
    }
    for (const st of this.testers.values()) if (st.c.hash !== c.hash && (st.par || st.solo)) this.stremio.remove(st.c.hash);
    let st = this.testers.get(c.hash);
    if (!st) { st = { c, cached: null, par: null, solo: null, ac: null, peers: 0 }; this.testers.set(c.hash, st); }
    if (st.solo) st.lastSolo = st.solo; // a re-test: the earlier result stands until the new one has measured as long
    st.solo = new Run();
    st.ac = this.stremio.openReader(c.hash, c.idx);
    this.current = st;
  }

  // Rough time until the best is confirmed: the rest of the parallel step, the current solo file, and the files
  // still ahead of it (most tests confirm within one or two solo files; never past the session limit).
  secondsLeft() {
    if (!this.running) return 0;
    const tick = this.cfg.tickMs / 1000, perFile = (this.cfg.soloMinSamples + 3) * tick;
    const since = (Date.now() - (this.probeStart ?? this.created)) / 1000;
    const best = this.bestSafeQ();
    let left;
    if (this.phase === 'solo') {
      const cur = this.current ? Math.max(tick, perFile - this.current.solo.speeds.length * tick) : 0;
      left = cur + perFile * Math.min(1, (this.soloQueue || []).filter((c) => c.q > best).length);
    } else left = Math.max(0, this.cfg.parallelSec - since) + perFile;
    return Math.max(1, Math.min(left, this.cfg.sessionMaxSec - since));
  }

  sendAnswer() {
    if (this.answered) return;
    this.answered = true;
    this.answerMs = Date.now() - this.created;
    this.answer();
    this.logState('request');
  }

  finish(reason) {
    if (!this.running) return;
    Object.assign(this, { running: false, stopReason: reason, stoppedAt: Date.now(), phase: 'done' });
    clearInterval(this.timer);
    this.sendAnswer();
    if (!this.testers.size) return this.log({ type: 'session', id: this.id, reason, tested: 0 });
    const items = this.items();
    for (const { c, st, v } of items) {
      if (st && !st.cached && v.lb && (v.alone || v.kind === 'safe')) this.speedCache.set(c.hash, v.lb, v.alone);
      if (st && v.lb) this.predictions.set(c.hash, { id: this.id, title: c.firstLine, required: c.required, lb: v.lb, safe: v.kind === 'safe', at: Date.now() });
    }
    const playing = reason === 'you started playing';
    const top = items[0];
    const warmTop = !playing && reason !== 'you opened another title' && top?.st && ['safe', 'border', 'wait'].includes(top.v.kind);
    for (const st of this.testers.values()) {
      if (warmTop && st === top.st) { this.warm.add(st.c, this.cfg.warmSeconds * 1000, st.ac); st.ac = null; this.audio.probe(st.c); continue; }
      st.ac?.abort(); st.ac = null;
      if (!playing && (st.par || st.solo)) setTimeout(() => { if (!this.playback.active && !this.warm.has(st.c.hash)) this.stremio.remove(st.c.hash); }, 3000);
    }
    this.logState('session');
    this.onUpdate(this);
  }

  logState(type) {
    this.log({ type, id: this.id, ms: this.answerMs ?? 0, elapsed: Date.now() - this.created, reason: this.stopReason ?? null, runtime: this.runtime, lineCap: Math.round(this.lineCap),
      probed: [...this.testers.values()].map((s) => {
        const v = this.verdict(s);
        return { t: s.c.firstLine, q: +s.c.q.toFixed(1), req: Math.round(s.c.required), v: v.kind, alone: !!v.alone, cached: !!s.cached, lb: Math.round(v.lb ?? 0),
          par: s.par?.speeds.map(Math.round), solo: s.solo?.speeds.map(Math.round) };
      }) });
  }
}
