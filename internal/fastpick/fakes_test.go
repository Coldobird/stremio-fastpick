package fastpick

// Fakes for FastPick's external boundaries (ports of test/fakes.mjs and the Stremio app fake of the JS tests):
// Stremio's streaming server, torrent add-ons / Cinemeta, the Stremio app's UI and playback.

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const MB = 1048576

// fakeHTTP is a loopback HTTP server a fake runs on.
type fakeHTTP struct{ server *httptest.Server }

func (f *fakeHTTP) start(handler http.Handler) { f.server = httptest.NewServer(handler) }

func (f *fakeHTTP) URL() string { return f.server.URL }

func (f *fakeHTTP) writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func (f *fakeHTTP) Stop() {
	f.server.CloseClientConnections()
	f.server.Close()
}

type swarm struct {
	cap     float64 // bytes/s when alone; 0 = dead
	delay   time.Duration
	ramp    time.Duration // 0: the server's default
	audio   []string
	hasRamp bool
}

// SwarmOptions: Delay is the time before the first peer answers; Ramp the time to reach full speed after that (slow
// swarms take longer, and start over each time the torrent is re-opened); Audio the file's audio track languages.
type SwarmOptions struct {
	Cap   float64
	Delay time.Duration
	Ramp  time.Duration
	Audio []string // nil: English
}

// FakeStremio is Stremio's streaming server. Torrents share one internet line: each engine gets min(its swarm's
// capacity, its fair share of the line), ramping up like real peers connecting. Engines keep downloading until removed.
type FakeStremio struct {
	fakeHTTP
	lineCap float64
	rampMs  float64

	mu      sync.Mutex
	swarms  map[string]swarm
	engines map[string]time.Time
	removed []string
	created []string
	readers map[string]int
}

func NewFakeStremio(lineCap float64) *FakeStremio {
	f := &FakeStremio{lineCap: lineCap, rampMs: 100, swarms: map[string]swarm{}, engines: map[string]time.Time{}, readers: map[string]int{}}
	f.start(http.HandlerFunc(f.route))
	return f
}

func (f *FakeStremio) AddSwarm(hash string, o SwarmOptions) {
	audio := o.Audio
	if audio == nil {
		audio = []string{"eng"}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.swarms[hash] = swarm{cap: o.Cap, delay: o.Delay, ramp: o.Ramp, audio: audio, hasRamp: o.Ramp > 0}
}

// speed of an engine now (lock held).
func (f *FakeStremio) speed(hash string) float64 {
	created, ok := f.engines[hash]
	s, known := f.swarms[hash]
	if !ok || !known || s.cap == 0 {
		return 0
	}
	active := 0
	for h := range f.engines {
		if f.swarms[h].cap > 0 {
			active++
		}
	}
	age := time.Since(created) - s.delay
	if age <= 0 {
		return 0
	}
	rampMs := f.rampMs
	if s.hasRamp {
		rampMs = float64(s.ramp.Milliseconds())
	}
	ramp := math.Min(1, float64(age.Milliseconds())/rampMs)
	return math.Min(s.cap, f.lineCap/float64(active)) * ramp
}

// open creates the engine if needed (lock held).
func (f *FakeStremio) open(hash string) {
	if _, ok := f.engines[hash]; !ok {
		f.engines[hash] = time.Now()
		f.created = append(f.created, hash)
	}
}

func (f *FakeStremio) route(w http.ResponseWriter, r *http.Request) {
	var p []string
	for _, x := range strings.Split(r.URL.Path, "/") {
		if x != "" {
			p = append(p, x)
		}
	}
	at := func(i int) string {
		if i < len(p) {
			return p[i]
		}
		return ""
	}
	switch {
	case at(0) == "settings":
		f.writeJSON(w, map[string]bool{"ok": true})
		return
	case at(0) == "hlsv2" && at(1) == "probe": // like ffprobe through the server: reading the file opens its engine
		media, _ := url.Parse(r.URL.Query().Get("mediaURL"))
		hash := strings.Split(strings.Trim(media.Path, "/"), "/")[0]
		f.mu.Lock()
		f.open(hash)
		audio := f.swarms[hash].audio
		f.mu.Unlock()
		streams := []map[string]string{}
		for _, language := range audio {
			streams = append(streams, map[string]string{"track": "audio", "language": language})
		}
		f.writeJSON(w, map[string]any{"format": map[string]string{"name": "matroska"}, "streams": streams})
		return
	case at(0) == "stats.json":
		f.mu.Lock()
		all := map[string]any{}
		for h := range f.engines {
			all[h] = map[string]any{"downloadSpeed": f.speed(h), "downloaded": 0, "peers": 5}
		}
		f.mu.Unlock()
		f.writeJSON(w, all)
		return
	}
	hash := at(0)
	if at(1) == "remove" {
		f.mu.Lock()
		delete(f.engines, hash)
		f.removed = append(f.removed, hash)
		f.mu.Unlock()
		f.writeJSON(w, map[string]any{})
		return
	}
	if at(2) == "stats.json" {
		f.mu.Lock()
		_, ok := f.engines[hash]
		var body any
		if ok {
			body = map[string]any{"downloadSpeed": f.speed(hash), "peers": 5}
		}
		f.mu.Unlock()
		f.writeJSON(w, body)
		return
	}
	// A file being read (downloaded): the engine keeps going until it is removed.
	f.mu.Lock()
	f.open(hash)
	f.readers[hash]++
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.readers[hash]--
		f.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "video/mp4")
	w.WriteHeader(http.StatusOK)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if _, err := w.Write(make([]byte, 1024)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}
}

// Created: every engine creation so far, in order (the same torrent can appear again after it was removed).
func (f *FakeStremio) Created() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.created...)
}

// Removed: every remove request so far, in order.
func (f *FakeStremio) Removed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.removed...)
}

// Engines: the torrents currently open.
func (f *FakeStremio) Engines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for h := range f.engines {
		out = append(out, h)
	}
	return out
}

// Readers: how many connections are reading this torrent's file right now.
func (f *FakeStremio) Readers(hash string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.readers[hash]
}

// File is a torrent file one add-on lists, and the swarm behind it.
type File struct {
	Name    string
	SizeGB  float64
	Cap     float64 // bytes/s when alone; 0 = dead swarm
	Res     string  // "" = 1080p
	Hash    string  // filled in when the title is set up
	File    string  // the file Torrentio matched inside the torrent
	Flags   string
	Plain   bool          // listed the way many other torrent add-ons do it
	Delay   time.Duration // time before the first peer answers
	Ramp    time.Duration
	Audio   []string
	Seeders int    // 0: 50
	URL     string // a stream that is not a torrent (a web link)
}

// stream is the file as an add-on lists it.
func (f File) stream() map[string]any {
	res := f.Res
	if res == "" {
		res = "1080p"
	}
	if f.URL != "" {
		return map[string]any{"name": "Web\n" + res, "title": f.Name, "url": f.URL}
	}
	if f.Plain {
		return map[string]any{"name": "Other\n" + res, "description": f.Name, "infoHash": f.Hash, "fileIdx": 0,
			"behaviorHints": map[string]any{"videoSize": f.SizeGB * 1073741824}}
	}
	seeders := f.Seeders
	if seeders == 0 {
		seeders = 50
	}
	title := f.Name + "\n"
	if f.File != "" {
		title += f.File + "\n"
	}
	title += fmt.Sprintf("👤 %d 💾 %s GB ⚙️ Fake", seeders, strconv.FormatFloat(f.SizeGB, 'f', -1, 64))
	if f.Flags != "" {
		title += "\n" + f.Flags
	}
	s := map[string]any{"name": "Torrentio\n" + res, "title": title, "infoHash": f.Hash, "fileIdx": 0}
	if f.File != "" {
		s["behaviorHints"] = map[string]any{"filename": f.File}
	}
	return s
}

var addonStreamPath = regexp.MustCompile(`^/stream/\w+/(.+)\.json$`)

// FakeAddons serves Torrentio-style stream lists and Cinemeta runtimes.
type FakeAddons struct {
	fakeHTTP
	mu         sync.Mutex
	lists      map[string][]map[string]any
	delays     map[string]time.Duration
	runtimeMin int
}

func NewFakeAddons() *FakeAddons {
	a := &FakeAddons{lists: map[string][]map[string]any{}, delays: map[string]time.Duration{}, runtimeMin: 45}
	a.start(http.HandlerFunc(a.route))
	return a
}

// SetStreams lists files for a title; delay is how long the add-on takes to answer for it.
func (a *FakeAddons) SetStreams(id string, files []File, delay time.Duration) {
	list := []map[string]any{}
	for _, f := range files {
		list = append(list, f.stream())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.delays[id] = delay
	a.lists[id] = list
}

// SetRuntimeMin is the runtime Cinemeta reports.
func (a *FakeAddons) SetRuntimeMin(min int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.runtimeMin = min
}

func (a *FakeAddons) route(w http.ResponseWriter, r *http.Request) {
	// Like Torrentio, which refuses Go's default User-Agent.
	if strings.HasPrefix(r.UserAgent(), "Go-http-client") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if m := addonStreamPath.FindStringSubmatch(r.URL.Path); m != nil {
		a.mu.Lock()
		list, delay := a.lists[m[1]], a.delays[m[1]]
		a.mu.Unlock()
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
		if list == nil {
			list = []map[string]any{}
		}
		a.writeJSON(w, map[string]any{"streams": list})
		return
	}
	if strings.HasPrefix(r.URL.Path, "/meta/") {
		a.mu.Lock()
		min := a.runtimeMin
		a.mu.Unlock()
		a.writeJSON(w, map[string]any{"meta": map[string]any{"runtime": fmt.Sprintf("%d min", min)}})
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

// FakeStremioApp is the Stremio app as FastPick's UI interface sees it: it shows the title last opened, and a
// refresh asks FastPick for that title's list again. connected = its debug port answers (otherwise FastPick cannot
// refresh it).
type FakeStremioApp struct {
	connected bool
	fetchList func(typ, id string) *StreamList

	mu        sync.Mutex
	page      string // the title shown; "" = Stremio's home
	refreshed []*StreamList
	failures  int
	off       string
	installed []string
}

func NewFakeStremioApp(connected bool, fetchList func(typ, id string) *StreamList) *FakeStremioApp {
	return &FakeStremioApp{connected: connected, fetchList: fetchList}
}

// FailNext: the next n refreshes time out (the app is busy).
func (a *FakeStremioApp) FailNext(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.failures = n
}

// Show makes the app show this title's page ("" = leave for the home page).
func (a *FakeStremioApp) Show(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.page = id
}

// SetOffReason: open but not refreshable (a Stremio update dropped its debug port).
func (a *FakeStremioApp) SetOffReason(reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.off = reason
}

// Refreshed: the lists the app got from its refreshes, in order.
func (a *FakeStremioApp) Refreshed() []*StreamList {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]*StreamList(nil), a.refreshed...)
}

func (a *FakeStremioApp) Reachable() bool { return a.connected }

func (a *FakeStremioApp) OffReason() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.connected {
		return ""
	}
	return a.off
}

// Install adds stream add-ons to the app (their manifest links).
func (a *FakeStremioApp) Install(links ...string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.installed = append(a.installed, links...)
}

func (a *FakeStremioApp) Addons() []string {
	if !a.connected {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.installed...)
}

func (a *FakeStremioApp) Showing(typ, id string) *bool {
	if !a.connected {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	yes := a.page == id
	return &yes
}

func (a *FakeStremioApp) Refresh(typ, id string) string {
	if !a.connected {
		return "Stremio debug port not reachable"
	}
	a.mu.Lock()
	if a.page != id {
		a.mu.Unlock()
		return "showing another title"
	}
	if a.failures > 0 {
		a.failures--
		a.mu.Unlock()
		return "timed out"
	}
	a.mu.Unlock()
	list := a.fetchList(typ, id)
	a.mu.Lock()
	a.refreshed = append(a.refreshed, list)
	a.mu.Unlock()
	return "refreshed"
}

// FakePlayback: whether you are watching something in Stremio.
type FakePlayback struct{ active atomic.Bool }

func (p *FakePlayback) Active() bool { return p.active.Load() }

// Start makes FastPick see playback; Stop ends it.
func (p *FakePlayback) Start() { p.active.Store(true) }
func (p *FakePlayback) Stop()  { p.active.Store(false) }
