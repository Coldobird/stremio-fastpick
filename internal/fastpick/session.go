package fastpick

import (
	"math"
	"slices"
	"sort"
	"sync"
	"time"
)

// SpeedTest is one speed test for one opened title.
//
//  1. parallel (ParallelSec): the best-quality and the lightest files download at the same time. They share your
//     line, so each speed is only a floor; this step finds dead/weak swarms and gets peers connected.
//  2. solo: in quality order, each plausible file downloads ALONE (every other test torrent removed) until it is
//     confirmed at >= Margin x the speed playback needs. The first one confirmed is the best quality that won't buffer.
//
// Torrents measured alone in the last SpeedCacheMs are not re-tested, so reopening a title answers instantly.
// The answer goes out when the best is confirmed or at FirstAnswerMs; testing continues in the background. When the
// list can be refreshed in the Stremio app (answerEarly), it goes out as soon as the sources are known.
//
// Everything is guarded by the app's lock (mu); it is released only while waiting for the network.
type SpeedTest struct {
	TestDeps
	Type, ID    string
	answerEarly bool
	slowBefore  bool // this show's sources were slow last time

	Created    time.Time
	testers    map[string]*Tester
	order      []string // testers' hashes in the order they were added
	Running    bool
	answered   bool
	answerCh   chan struct{}
	stopCh     chan struct{}
	phase      string
	lineCap    float64
	current    *Tester
	Round      int
	watching   *bool // whether Stremio shows this title's page; nil = cannot tell
	watchedAt  time.Time
	busy       bool
	StopReason string
	Err        string
	tio        []Stream
	cands      []*Candidate
	ranked     []*Candidate
	alive      []*Candidate
	serverUp   bool
	runtime    float64
	probeStart time.Time
	soloQueue  []*Candidate
	looksSlow  bool
	answerMs   int64
	recorded   bool
	shown      *shownList
}

// TestDeps is what a test uses from the app.
type TestDeps struct {
	mu          *sync.Mutex
	cfg         Config
	stremio     *StremioServer
	sources     *Sources
	log         func(Entry)
	playback    Playback
	warm        *WarmPool
	predictions map[string]*Prediction
	speedCache  *SpeedCache
	line        *LineCapacity
	audio       *AudioCheck
	onUpdate    func(*SpeedTest)
	// watched: whether Stremio still shows this title's page (true/false), or nil when it cannot tell.
	watched func(typ, id string) *bool
}

// Tester is one file being (or having been) measured.
type Tester struct {
	C          *Candidate
	Cached     *CachedSpeed
	Par        *Run
	Solo       *Run
	LastSolo   *Run
	stopRead   func()
	silentRuns int
}

func (st *Tester) stopReading() {
	if st.stopRead != nil {
		st.stopRead()
		st.stopRead = nil
	}
}

// Verdict on a file. HasLB: a speed (LB, bytes/s), with Ratio to what it needs.
type Verdict struct {
	Kind  string
	HasLB bool
	LB    float64
	Ratio float64
	Alone bool
	Wait  float64 // seconds to let it load first ("wait")
}

type Item struct {
	C  *Candidate
	St *Tester
	V  Verdict
}

// Prediction: what a test said about a torrent, compared with real playback by SelfCheck.
type Prediction struct {
	ID, Title    string
	Required, LB float64
	Safe         bool
	At           time.Time
}

var kindOrder = map[string]int{"safe": 0, "border": 1, "wait": 1, "slow": 1, "testing": 2, "untested": 3, "nopeers": 4, "dead": 5, "wrongfile": 6}

// Reasons that leave the result incomplete: reopening the title starts a fresh test.
var incompleteReasons = map[string]bool{"you opened another title": true, "Stremio streaming server stopped": true}

const watchCheck = 5 * time.Second // how often to ask Stremio whether the title's page is still open

// rising: still speeding up: the last 3 readings average 15% above the 3 before.
func rising(speeds []float64) bool {
	n := len(speeds)
	return n >= 6 && avg(speeds[n-3:]) > 1.15*avg(speeds[n-6:n-3])
}

// NewSpeedTest starts a test (the caller holds the lock).
func NewSpeedTest(deps TestDeps, typ, id string, answerEarly, slowBefore bool) *SpeedTest {
	t := &SpeedTest{TestDeps: deps, Type: typ, ID: id, answerEarly: answerEarly, slowBefore: slowBefore, Created: time.Now(),
		testers: map[string]*Tester{}, Running: true, answerCh: make(chan struct{}), stopCh: make(chan struct{}), phase: "starting", Round: 1}
	go func() {
		if err := t.safeInit(); err != nil {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.Err = err.Error()
			t.log(Entry{"type": "error", "id": id, "err": t.Err})
			t.finish("error")
		}
	}()
	return t
}

// unlocked runs a network wait without holding the lock.
func (t *SpeedTest) unlocked(f func()) {
	t.mu.Unlock()
	defer t.mu.Lock()
	f()
}

// Answered is closed when the first answer may go out.
func (t *SpeedTest) Answered() <-chan struct{} { return t.answerCh }

func (t *SpeedTest) Incomplete() bool {
	return !t.Running && (incompleteReasons[t.StopReason] || t.Err != "")
}

func (t *SpeedTest) addTester(st *Tester) {
	if t.testers[st.C.Hash] == nil {
		t.order = append(t.order, st.C.Hash)
	}
	t.testers[st.C.Hash] = st
}

func (t *SpeedTest) testerList() []*Tester {
	out := make([]*Tester, 0, len(t.order))
	for _, h := range t.order {
		out = append(out, t.testers[h])
	}
	return out
}

func (t *SpeedTest) init() error {
	var streams []Stream
	var err error
	var runtime float64
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); streams, err = t.sources.Streams(t.Type, t.ID) }()
	go func() { defer wg.Done(); runtime = t.sources.RuntimeSec(t.Type, t.ID) }()
	wg.Wait()
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.Running { // cancelled while the sources loaded (you opened another title)
		return nil
	}
	t.tio = streams
	var cands []*Candidate
	for _, s := range streams {
		if s.InfoHash() == "" {
			continue
		}
		c := ParseCandidate(s)
		if t.cfg.MaxHeight == 0 || c.Res <= t.cfg.MaxHeight {
			cands = append(cands, c)
		}
	}
	t.cands = t.audio.Filter(cands)
	if len(t.cands) == 0 {
		t.finish("no sources")
		return nil
	}
	var up bool
	t.unlocked(func() { up = t.stremio.IsUp() })
	t.serverUp = up
	if !t.Running {
		return nil
	}
	if !up {
		t.log(Entry{"type": "error", "id": t.ID, "err": "stremio streaming server not reachable"})
		t.finish("Stremio streaming server stopped")
		return nil
	}

	t.runtime = runtime
	if t.runtime == 0 {
		t.runtime = 45 * 60
		if t.Type == "movie" {
			t.runtime = 110 * 60
		}
	}
	for _, c := range t.cands {
		if c.Size > 0 {
			c.Required = c.Size / t.runtime
		} else {
			c.Required = t.cfg.AssumeMbps * 1e6 / 8
		}
		c.BaseQ = QualityScore(c, t.cfg)
		c.bonus = t.audio.Bonus
		c.WrongFile = LooksLikeWrongFile(c, t.runtime)
	}
	t.ranked = slices.Clone(t.cands)
	sort.SliceStable(t.ranked, func(i, j int) bool { return t.ranked[i].Q() > t.ranked[j].Q() })
	// Live seeder counts are for display; testing starts right away instead of waiting for the trackers.
	hashes := make([]string, len(t.cands))
	for i, c := range t.cands {
		hashes[i] = c.Hash
	}
	go func() {
		defer logPanics(t.log)
		live := t.sources.LiveSeeders(hashes)
		t.mu.Lock()
		defer t.mu.Unlock()
		for _, c := range t.cands {
			if l, ok := live[c.Hash]; ok {
				c.Live = &l
			}
		}
	}()

	for _, c := range t.ranked {
		if hit := t.speedCache.Get(c.Hash); hit != nil {
			t.addTester(&Tester{C: c, Cached: hit})
		}
	}
	var real, seeded []*Candidate
	for _, c := range t.ranked {
		if !c.WrongFile {
			real = append(real, c)
			if c.Seeders == nil || *c.Seeders != 0 {
				seeded = append(seeded, c)
			}
		}
	}
	t.alive = real
	if len(seeded) > 0 {
		t.alive = seeded
	}
	t.probeStart = time.Now()
	if t.bestConfirmed() {
		t.finish("best quality confirmed (measured earlier)")
		return nil
	}
	var untested []*Candidate
	for _, c := range t.alive {
		if t.testers[c.Hash] == nil {
			untested = append(untested, c)
		}
	}
	var light []*Candidate
	for _, c := range untested {
		if c.Res == untested[0].Res {
			light = append(light, c)
		}
	}
	sort.SliceStable(light, func(i, j int) bool { return light[i].Required < light[j].Required })
	var first []*Candidate
	for _, c := range append(untested[:min(t.cfg.ProbeBest, len(untested))], light[:min(t.cfg.ProbeLight, len(light))]...) {
		if !slices.Contains(first, c) {
			first = append(first, c)
		}
	}

	t.phase = "parallel"
	for _, c := range first {
		t.addTester(&Tester{C: c, Par: NewRun(), stopRead: t.stremio.OpenReader(c.Hash, c.Idx)})
	}
	go t.loop()
	if len(first) == 0 {
		t.startSolo()
	}
	if t.answerEarly {
		t.sendAnswer() // the list (in quality order, "still testing") is refreshed when done
	}
	return nil
}

func (t *SpeedTest) loop() {
	ticker := time.NewTicker(ms(t.cfg.TickMs))
	defer ticker.Stop()
	for {
		select {
		case <-t.stopCh:
			return
		case <-ticker.C:
			t.tick()
			select { // a tick that came due during a slow one is dropped, so readings stay a tick apart
			case <-ticker.C:
			default:
			}
		}
	}
}

// soloRun is the solo run that speaks for a file: a re-test (later round) once it has measured as long as the
// previous one.
func (t *SpeedTest) soloRun(st *Tester) *Run {
	if st.Solo == nil || st.LastSolo == nil {
		if st.Solo != nil {
			return st.Solo
		}
		return st.LastSolo
	}
	if st.Solo.Done || len(st.Solo.Speeds) >= len(st.LastSolo.Speeds) {
		return st.Solo
	}
	return st.LastSolo
}

func (t *SpeedTest) verdict(st *Tester) Verdict {
	if st == nil {
		return Verdict{Kind: "untested"}
	}
	solo := t.soloRun(st)
	v := Verdict{}
	switch {
	case solo != nil && len(solo.Speeds) >= t.cfg.MinSamples:
		v.LB, v.HasLB = LowerBound(solo.Speeds, t.cfg.MinSamples)
		v.Alone = true
	case st.Cached != nil:
		v.LB, v.HasLB, v.Alone = st.Cached.LB, true, st.Cached.Alone
	case st.Par != nil && st.Par.HasData():
		v.LB, v.HasLB = LowerBound(st.Par.Speeds, t.cfg.MinSamples)
	}
	finished := st.Par != nil && st.Par.Done
	if solo != nil {
		finished = solo.Done
	}
	var few []float64
	if solo != nil && len(solo.Speeds) > 0 {
		few = solo.Speeds
	} else if st.Par != nil {
		few = st.Par.Speeds
	}
	if !v.HasLB && finished && len(few) > 0 { // data arrived too late for a full estimate: use what there is
		v.LB, v.HasLB = avg(few), true
		v.Alone = solo != nil && len(solo.Speeds) > 0
	}
	if !v.HasLB {
		run := solo
		if run == nil {
			run = st.Par
		}
		silent := run != nil && (run.Done || run.SilentFor(sec(t.cfg.DeadSeconds)))
		if silent && !(st.Par != nil && st.Par.HasData()) {
			return Verdict{Kind: "dead"}
		}
		return Verdict{Kind: "testing"}
	}
	v.Ratio = v.LB / st.C.Required
	switch {
	case v.Ratio >= t.cfg.Margin:
		v.Kind = "safe"
	case v.Ratio >= 1:
		v.Kind = "border"
	default:
		v.Wait = t.runtime * (st.C.Required/math.Max(v.LB, 1) - 1)
		v.Kind = "wait"
		if v.Wait > t.runtime/3 {
			v.Kind = "slow"
		}
	}
	return v
}

// Items: all candidates, best first: confirmed-safe by quality, then measured by speed ratio, then the rest by quality.
func (t *SpeedTest) Items() []Item {
	items := make([]Item, 0, len(t.ranked))
	for _, c := range t.ranked {
		st := t.testers[c.Hash]
		var v Verdict
		switch {
		case c.WrongFile:
			v = Verdict{Kind: "wrongfile"}
		case c.Live != nil && c.Live.S == 0 && st == nil:
			v = Verdict{Kind: "nopeers"}
		default:
			v = t.verdict(st)
		}
		items = append(items, Item{c, st, v})
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if kindOrder[a.V.Kind] != kindOrder[b.V.Kind] {
			return kindOrder[a.V.Kind] < kindOrder[b.V.Kind]
		}
		if kindOrder[a.V.Kind] == 1 {
			return a.V.Ratio > b.V.Ratio
		}
		return a.C.Q() > b.C.Q()
	})
	return items
}

// bestSafeQ: with an audio language set, only files tested alone (when their audio is checked) or measured earlier
// count.
func (t *SpeedTest) bestSafeQ() float64 {
	best := math.Inf(-1)
	for _, st := range t.testerList() {
		solo := t.soloRun(st)
		if t.verdict(st).Kind == "safe" && (!t.audio.Ranks() || solo != nil && solo.Done || st.Cached != nil) {
			best = math.Max(best, st.C.Q())
		}
	}
	return best
}

// bestConfirmed: every file of higher quality than the best confirmed-safe one is already settled (dead or measured
// alone).
func (t *SpeedTest) bestConfirmed() bool {
	best := t.bestSafeQ()
	if math.IsInf(best, -1) {
		return false
	}
	for _, c := range t.alive {
		st := t.testers[c.Hash]
		settled := st != nil && (st.Cached != nil || t.soloRun(st) != nil && t.soloRun(st).Done || t.verdict(st).Kind == "dead")
		if c.Q() > best && !settled {
			return false
		}
	}
	return true
}

// keepsGoing: keep testing in longer rounds while you are still on the title's page in Stremio (the list there can
// be refreshed) and nothing plays: slow swarms (old series) need minutes to reach their speed.
func (t *SpeedTest) keepsGoing() bool { return t.answerEarly && t.watching != nil && *t.watching }

// wasSlow, for the show's history once the test is over: true (slow), false (a good source was found quickly), or
// nil (stopped before it could tell).
func (t *SpeedTest) wasSlow() *bool {
	yes, no := true, false
	if t.Round > 1 || t.looksSlow {
		return &yes
	}
	if !math.IsInf(t.bestSafeQ(), -1) {
		return &no
	}
	return nil
}

// SlowSources: slow last time for this show, nothing fast enough in step 1, or a longer round was needed.
func (t *SpeedTest) SlowSources() bool {
	return t.Running && (t.slowBefore || t.looksSlow || t.Round > 1)
}

func (t *SpeedTest) maxSec() float64 {
	if t.keepsGoing() {
		return t.cfg.LongTestMaxSec
	}
	return t.cfg.SessionMaxSec
}

// safeInit is init, with a bug (panic) reported as the test's error instead of stopping FastPick.
func (t *SpeedTest) safeInit() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = panicError(t.log, r)
		}
	}()
	return t.init()
}

func (t *SpeedTest) tick() {
	t.mu.Lock()
	defer t.mu.Unlock()
	defer func() {
		if r := recover(); r != nil { // a bug ends this test (reopening the title starts a new one), not FastPick
			t.busy = false
			t.Err = panicError(t.log, r).Error()
			t.finish("error")
		}
	}()
	if !t.Running || t.busy {
		return
	}
	t.busy = true
	t.tickSteps()
	t.busy = false
	if t.Running {
		t.onUpdate(t)
	}
}

func (t *SpeedTest) tickSteps() {
	if t.playback.Active() {
		t.finish("you started playing")
		return
	}
	if time.Since(t.watchedAt) >= watchCheck {
		t.watchedAt = time.Now()
		var w *bool
		t.unlocked(func() { w = t.watched(t.Type, t.ID) })
		t.watching = w
	}
	if !t.Running {
		return
	}
	if t.Round > 1 && t.watching != nil && !*t.watching {
		t.finish("you left the title")
		return
	}
	if time.Since(t.probeStart) > sec(t.maxSec()) {
		t.finish("time limit")
		return
	}
	switch t.phase {
	case "parallel":
		t.tickParallel()
	case "solo":
		t.tickSolo()
	}
	if t.Running && time.Since(t.Created) >= ms(t.cfg.FirstAnswerMs) {
		t.sendAnswer()
	}
}

func (t *SpeedTest) tickParallel() {
	var sts []*Tester
	for _, st := range t.testerList() {
		if st.Par != nil && !st.Par.Done {
			sts = append(sts, st)
		}
	}
	stats := make([]*TorrentStats, len(sts))
	allNil, up := true, true
	t.unlocked(func() {
		var wg sync.WaitGroup
		for i, st := range sts {
			wg.Add(1)
			go func() { defer wg.Done(); stats[i] = t.stremio.Stats(st.C.Hash, st.C.Idx) }()
		}
		wg.Wait()
		for _, s := range stats {
			allNil = allNil && s == nil
		}
		if allNil {
			up = t.stremio.IsUp()
		}
	})
	if !t.Running {
		return
	}
	if allNil && !up {
		t.finish("Stremio streaming server stopped")
		return
	}
	total := 0.0
	for i, st := range sts {
		st.Par.Record(stats[i])
		if n := len(st.Par.Speeds); n > 0 {
			total += st.Par.Speeds[n-1]
		}
	}
	t.lineCap = math.Max(t.lineCap, total)
	t.line.Observe(t.lineCap)
	// With an audio language set, the pick is only confirmed alone, where its audio tracks are checked.
	if !t.audio.Ranks() && t.bestConfirmed() {
		t.finish("best quality confirmed")
		return
	}
	// Peers take 3-8 s to connect: wait until every file that sends data has enough readings (files still silent
	// after ParallelSec get a solo test later), but never longer than ParallelMaxSec.
	elapsed := time.Since(t.probeStart)
	ready := true
	for _, st := range sts {
		ready = ready && (len(st.Par.Speeds) >= t.cfg.MinSamples+1 || !st.Par.HasData() && elapsed >= sec(t.cfg.ParallelSec))
	}
	if ready && elapsed >= sec(t.cfg.ParallelSec) || elapsed >= sec(t.cfg.ParallelMaxSec) {
		t.startSolo()
	}
}

func (t *SpeedTest) tickSolo() {
	st := t.current
	var stats *TorrentStats
	up := true
	t.unlocked(func() {
		stats = t.stremio.Stats(st.C.Hash, st.C.Idx)
		if stats == nil {
			up = t.stremio.IsUp()
		}
	})
	if !t.Running {
		return
	}
	if stats == nil && !up {
		t.finish("Stremio streaming server stopped")
		return
	}
	st.Solo.Record(stats)
	n := len(st.Solo.Speeds)
	lb, ok := LowerBound(st.Solo.Speeds, t.cfg.MinSamples)
	ratio := 0.0
	if ok {
		ratio = lb / st.C.Required
	}
	// Probed only while alone (a probe delays the torrent's removal, and parallel files are removed right after
	// step 1) and only once it is at least half as fast as it needs: on a trickle, ffprobe takes minutes.
	if st.Solo.HasData() && ratio >= 0.5 {
		t.audio.Probe(st.C)
	}
	// Three readings confirm a file only when it is clearly fast (1.5x the margin); a closer call needs twice as
	// many, so a short burst does not earn "Plays smoothly".
	need := t.cfg.SoloMinSamples * 2
	if ratio >= 1.5*t.cfg.Margin {
		need = t.cfg.SoloMinSamples
	}
	if n >= need && ratio >= t.cfg.Margin {
		if t.audio.Ranks() && t.audio.Probing(st.C) {
			return // fast enough: wait for its audio check
		}
		st.Solo.Done = true
		// Fast enough, but its audio check showed it lacks the chosen language: keep looking for one that has it.
		if st.C.Q() < st.C.BaseQ {
			t.nextSolo()
			return
		}
		// A better file still waiting for its turn alone (it started late in step 1, or was not in it) is tried
		// first. While testing goes on, better (slower-starting) files get more rounds; else this is the best that plays.
		betterWaiting := slices.ContainsFunc(t.soloQueue, func(c *Candidate) bool { return c.Q() > st.C.Q() })
		betterReachable := slices.ContainsFunc(t.alive, func(c *Candidate) bool { return c.Q() > st.C.Q() && t.reachable(c) })
		if !betterWaiting && (!t.keepsGoing() || !betterReachable) {
			t.finish("best quality confirmed")
			return
		}
		t.nextSolo()
		return
	}
	// Round 1 gives each file SoloMaxSamples ticks alone, later rounds 3x, 6x, 12x that (up to SoloMaxRoundSec):
	// a West Wing pack took ~50 s to reach the speed it needed. A file still speeding up is never given up on early.
	factor := 1.0
	if t.Round > 1 {
		factor = 3 * math.Pow(2, float64(t.Round-2))
	}
	window := math.Min(float64(t.cfg.SoloMaxSamples)*factor, t.cfg.SoloMaxRoundSec/(t.cfg.TickMs/1000))
	var giveUp bool
	if !rising(st.Solo.Speeds) {
		if t.Round == 1 {
			giveUp = n >= t.cfg.SoloMinSamples+2 && ratio < t.cfg.SoloGiveUpRatio
		} else {
			giveUp = float64(n) >= window/2 && ratio < t.cfg.SoloGiveUpRatio/2
		}
	}
	silent := st.Solo.SilentFor(sec(t.cfg.DeadSeconds * float64(t.Round)))
	if silent || float64(n) >= window || giveUp {
		st.Solo.Done = true
		if !st.Solo.HasData() {
			st.silentRuns++
		}
		t.nextSolo()
	}
}

// worthAnotherRound: another, longer round is worth it for a file never tested alone, or one that got somewhere: it
// reached a quarter of the speed it needs, or was still speeding up. Files silent alone twice are written off.
func (t *SpeedTest) worthAnotherRound(c *Candidate) bool {
	st := t.testers[c.Hash]
	if st == nil || st.Solo == nil || !st.Solo.Done {
		return true
	}
	if !st.Solo.HasData() {
		return st.silentRuns < 2
	}
	return maxOf(st.Solo.Speeds) >= 0.25*c.Required || rising(st.Solo.Speeds)
}

func (t *SpeedTest) reachable(c *Candidate) bool { return t.line.CanReach(c.Required * t.cfg.Margin) }

// startRound: next round: every file better than the best confirmed one is tested alone again, for longer.
func (t *SpeedTest) startRound() {
	best := t.bestSafeQ()
	var queue []*Candidate
	for _, c := range t.alive {
		if c.Q() > best && t.reachable(c) && t.worthAnotherRound(c) {
			queue = append(queue, c)
		}
	}
	sort.SliceStable(queue, func(i, j int) bool { return queue[i].Q() > queue[j].Q() })
	if len(queue) == 0 {
		if !math.IsInf(best, -1) {
			t.finish("best quality confirmed")
		} else {
			t.finish("all worthwhile sources tested")
		}
		return
	}
	t.Round++
	t.log(Entry{"type": "round", "id": t.ID, "round": t.Round, "files": len(queue)})
	t.soloQueue = queue
	t.nextSolo()
}

// startSolo orders the solo step, each group by quality: files measured in step 1 that look plausible, files that
// only started sending late, never-tested files, files that stayed silent in step 1, then files that need more than
// the line has delivered so far. Files below a confirmed-safe quality are skipped.
func (t *SpeedTest) startSolo() {
	t.phase = "solo"
	var par []*Tester
	for _, st := range t.testerList() {
		if st.Par != nil {
			par = append(par, st)
		}
	}
	byQ := func(keep func(*Tester) bool) []*Candidate {
		var out []*Candidate
		for _, st := range par {
			if keep(st) && t.reachable(st.C) {
				out = append(out, st.C)
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Q() > out[j].Q() })
		return out
	}
	measured := byQ(func(st *Tester) bool {
		lb, ok := LowerBound(st.Par.Speeds, t.cfg.MinSamples)
		return ok && lb*float64(len(par)) >= st.C.Required
	})
	late := byQ(func(st *Tester) bool {
		_, ok := LowerBound(st.Par.Speeds, t.cfg.MinSamples)
		return st.Par.HasData() && !ok
	})
	var fresh, beyond []*Candidate
	for _, c := range t.alive {
		if t.testers[c.Hash] == nil && t.reachable(c) {
			fresh = append(fresh, c)
		}
		// Files that need more than the line has ever delivered go last: the line may simply not have been pushed yet.
		if !t.reachable(c) && !c.WrongFile {
			beyond = append(beyond, c)
		}
	}
	silent := byQ(func(st *Tester) bool { return !st.Par.HasData() })
	sort.SliceStable(beyond, func(i, j int) bool { return beyond[i].Q() > beyond[j].Q() })
	t.soloQueue = slices.Concat(measured, late, fresh, silent, beyond)
	// None of the best-quality files looked fast enough in step 1, even allowing for the shared line: finding a good
	// one will take a while (only lower qualities, or nothing, may play).
	if !slices.ContainsFunc(measured, func(c *Candidate) bool {
		return slices.Index(t.alive, c) < t.cfg.ProbeBest && slices.Index(t.alive, c) >= 0
	}) {
		t.looksSlow = true
	}
	for _, st := range par {
		st.Par.Done = true
		st.stopReading()
	}
	t.nextSolo()
}

func (t *SpeedTest) nextSolo() {
	if !t.Running {
		return // never opens a download after the test stopped
	}
	if t.current != nil {
		t.stremio.Remove(t.current.C.Hash)
	}
	best := t.bestSafeQ()
	for len(t.soloQueue) > 0 && t.soloQueue[0].Q() <= best {
		t.soloQueue = t.soloQueue[1:]
	}
	if len(t.soloQueue) == 0 {
		t.current = nil
		if t.keepsGoing() {
			t.startRound()
		} else {
			t.finish("all worthwhile sources tested")
		}
		return
	}
	c := t.soloQueue[0]
	t.soloQueue = t.soloQueue[1:]
	for _, st := range t.testerList() {
		if st.C.Hash != c.Hash && (st.Par != nil || st.Solo != nil) {
			t.stremio.Remove(st.C.Hash)
		}
	}
	st := t.testers[c.Hash]
	if st == nil {
		st = &Tester{C: c}
		t.addTester(st)
	}
	if st.Solo != nil {
		st.LastSolo = st.Solo // a re-test: the earlier result stands until the new one has measured as long
	}
	st.Solo = NewRun()
	st.stopReading()
	st.stopRead = t.stremio.OpenReader(c.Hash, c.Idx)
	t.current = st
}

// SecondsLeft: rough time until the best is confirmed: the rest of the parallel step, the current solo file, and the
// files still ahead of it (most tests confirm within one or two solo files; never past the session limit).
func (t *SpeedTest) SecondsLeft() float64 {
	if !t.Running {
		return 0
	}
	tick := t.cfg.TickMs / 1000
	perFile := float64(t.cfg.SoloMinSamples+3) * tick
	start := t.probeStart
	if start.IsZero() {
		start = t.Created
	}
	since := time.Since(start).Seconds()
	best := t.bestSafeQ()
	var left float64
	if t.phase == "solo" {
		cur := 0.0
		if t.current != nil {
			cur = math.Max(tick, perFile-float64(len(t.current.Solo.Speeds))*tick)
		}
		ahead := 0.0
		if slices.ContainsFunc(t.soloQueue, func(c *Candidate) bool { return c.Q() > best }) {
			ahead = 1
		}
		left = cur + perFile*ahead
	} else {
		left = math.Max(0, t.cfg.ParallelSec-since) + perFile
	}
	return math.Max(1, math.Min(left, t.cfg.SessionMaxSec-since))
}

func (t *SpeedTest) sendAnswer() {
	if t.answered {
		return
	}
	t.answered = true
	t.answerMs = time.Since(t.Created).Milliseconds()
	close(t.answerCh)
	t.logState("request")
}

// finish ends the test (the caller holds the lock).
func (t *SpeedTest) finish(reason string) {
	if !t.Running {
		return
	}
	t.Running, t.StopReason, t.phase = false, reason, "done"
	close(t.stopCh)
	t.sendAnswer()
	if len(t.testers) == 0 {
		t.log(Entry{"type": "session", "id": t.ID, "reason": reason, "tested": 0})
		return
	}
	items := t.Items()
	for _, it := range items {
		if it.St != nil && it.St.Cached == nil && it.V.LB != 0 && (it.V.Alone || it.V.Kind == "safe") {
			t.speedCache.Set(it.C.Hash, it.V.LB, it.V.Alone)
		}
		if it.St != nil && it.V.LB != 0 {
			t.predictions[it.C.Hash] = &Prediction{ID: t.ID, Title: it.C.FirstLine, Required: it.C.Required, LB: it.V.LB, Safe: it.V.Kind == "safe", At: time.Now()}
		}
	}
	playing := reason == "you started playing"
	var top *Item
	if len(items) > 0 {
		top = &items[0]
	}
	warmTop := !playing && reason != "you opened another title" && top != nil && top.St != nil && slices.Contains([]string{"safe", "border", "wait"}, top.V.Kind)
	for _, st := range t.testerList() {
		if warmTop && st == top.St {
			t.warm.Add(st.C, sec(t.cfg.WarmSeconds), st.stopRead)
			st.stopRead = nil
			t.audio.Probe(st.C)
			continue
		}
		st.stopReading()
		if !playing && (st.Par != nil || st.Solo != nil) {
			hash := st.C.Hash
			time.AfterFunc(3*time.Second, func() {
				defer logPanics(t.log)
				t.mu.Lock()
				defer t.mu.Unlock()
				if !t.playback.Active() && !t.warm.Has(hash) {
					t.stremio.Remove(hash)
				}
			})
		}
	}
	t.logState("session")
	t.onUpdate(t)
}

func (t *SpeedTest) logState(typ string) {
	probed := []map[string]any{}
	for _, st := range t.testerList() {
		v := t.verdict(st)
		p := map[string]any{"t": st.C.FirstLine, "q": math.Round(st.C.Q()*10) / 10, "req": math.Round(st.C.Required), "v": v.Kind,
			"alone": v.Alone, "cached": st.Cached != nil, "lb": math.Round(v.LB)}
		if st.Par != nil {
			p["par"] = rounded(st.Par.Speeds)
		}
		if st.Solo != nil {
			p["solo"] = rounded(st.Solo.Speeds)
		}
		probed = append(probed, p)
	}
	var reason any
	if t.StopReason != "" {
		reason = t.StopReason
	}
	t.log(Entry{"type": typ, "id": t.ID, "ms": t.answerMs, "elapsed": time.Since(t.Created).Milliseconds(), "reason": reason,
		"runtime": t.runtime, "lineCap": math.Round(t.lineCap), "probed": probed})
}

func rounded(xs []float64) []float64 {
	out := make([]float64, len(xs))
	for i, x := range xs {
		out[i] = math.Round(x)
	}
	return out
}
