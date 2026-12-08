package fastpick

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Entry is one line of the log (JSON).
type Entry map[string]any

// panicError logs a bug (a recovered panic) with where it happened, and returns it as an error.
func panicError(log func(Entry), r any) error {
	err := fmt.Errorf("internal error: %v", r)
	log(Entry{"type": "error", "err": err.Error(), "stack": string(debug.Stack())})
	return err
}

// logPanics, deferred at the top of background work, logs a bug instead of letting it stop FastPick.
func logPanics(log func(Entry)) {
	if r := recover(); r != nil {
		panicError(log, r)
	}
}

// Playback tells whether you are watching something in Stremio.
type Playback interface{ Active() bool }

// UI refreshes the list in the Stremio app (StremioUI; nil: not available).
type UI interface {
	Reachable() bool
	OffReason() string
	Refresh(typ, id string) string
	Showing(typ, id string) *bool
	Addons() []string // manifest links of the stream add-ons installed in the app (nil: cannot tell)
}

// Verdicts that come from a measurement (the list shows something better than "Testing…").
var measured = map[string]bool{"safe": true, "border": true, "wait": true, "slow": true}

// Tests stopped for these reasons have nothing new to show.
var stoppedFromOutside = map[string]bool{"you started playing": true, "shutting down": true, "you opened another title": true,
	"settings changed": true, "you left the title": true}

const (
	refreshRetry = 2 * time.Second
	finishedKeep = 50 // finished tests kept in memory (reopening one of them answers at once)
)

var (
	localHost = regexp.MustCompile(`(?i)^(127\.0\.0\.1|localhost)(:\d+)?$`)
	// Stremio's apps load their page from web.stremio.com (desktop 5 and the web app) or app.strem.io (older apps);
	// native apps and local programs send no Origin.
	stremioOrigin = regexp.MustCompile(`(?i)^https://([a-z0-9-]+\.)*(stremio\.com|strem\.io)$`)
	validID       = regexp.MustCompile(`^tt\d+(:\d+:\d+)?$`) // IMDb id, plus season:episode for series
	streamRoute   = regexp.MustCompile(`^/stream/(movie|series)/([^/]+)\.json$`)
)

// shownList is what the list on screen in Stremio showed when it was last sent.
type shownList struct {
	top                   string
	measured, slow, final bool
	at                    time.Time
	round                 int
	refreshing            bool
	retries               int
}

// AppOptions: files are optional ("" = not kept).
type AppOptions struct {
	Cfg                                           Config
	Version                                       string
	Log                                           func(Entry)
	Playback                                      Playback
	LogFile, StateFile, SettingsFile, HistoryFile string
	Logo                                          []byte
	UI                                            UI
}

// App wires everything together. One lock (mu) guards the tests, settings, history, warm pool and audio checks.
type App struct {
	AppOptions
	mu          sync.Mutex
	history     *ShowHistory
	line        *LineCapacity
	Stremio     *StremioServer
	settings    *Settings
	audio       *AudioCheck
	sources     *Sources
	warm        *WarmPool
	speedCache  *SpeedCache
	predictions map[string]*Prediction
	tests       map[string]*SpeedTest
	order       []string // test ids, oldest first
	server      *http.Server
}

func NewApp(o AppOptions) *App {
	a := &App{AppOptions: o, history: NewShowHistory(o.HistoryFile, o.Log), line: NewLineCapacity(o.StateFile, o.Log),
		settings: NewSettings(o.SettingsFile, o.Log), speedCache: NewSpeedCache(ms(o.Cfg.SpeedCacheMs)),
		predictions: map[string]*Prediction{}, tests: map[string]*SpeedTest{}}
	a.Stremio = NewStremioServer(o.Cfg.StremioServer, func() bool { return !o.Playback.Active() })
	a.audio = NewAudioCheck(&a.mu, a.Stremio, a.settings)
	a.sources = NewSources(o.Cfg, func() []string {
		if a.UI == nil {
			return nil
		}
		return a.UI.Addons()
	})
	a.warm = NewWarmPool(&a.mu, a.Stremio)
	return a
}

// Manifest is what Stremio reads to install the add-on.
func (a *App) Manifest(host string) map[string]any {
	return map[string]any{
		"id": "local.fastpick", "version": a.Version, "name": "FastPick",
		"description": "Torrent sources tested for real download speed on your internet; the best quality that will not buffer goes first.",
		"resources":   []string{"stream"}, "types": []string{"movie", "series"}, "idPrefixes": []string{"tt"}, "catalogs": []any{},
		"behaviorHints": map[string]bool{"configurable": true, "configurationRequired": false},
		"logo":          "http://" + host + "/logo.png",
	}
}

func (a *App) removeTest(id string) {
	delete(a.tests, id)
	a.order = slices.DeleteFunc(a.order, func(x string) bool { return x == id })
}

// testFor: one title is tested at a time (tests compete for the line). Reopening a title reuses its test unless it
// is old or was cut short (you opened another title meanwhile, or the streaming server stopped).
// answerEarly: the list can be refreshed in the Stremio app later, so answer as soon as the sources are known.
func (a *App) testFor(typ, id string, answerEarly bool) *SpeedTest {
	t := a.tests[id]
	a.Log(Entry{"type": "hit", "id": id, "existing": t != nil, "running": t != nil && t.Running})
	if t != nil && time.Since(t.Created) <= ms(a.Cfg.CacheMs) && !t.Incomplete() {
		return t
	}
	for _, other := range a.tests {
		other.finish("you opened another title")
	}
	a.warm.DropAll() // an earlier title's warm download would share the line with this test
	deps := TestDeps{mu: &a.mu, cfg: a.Cfg, stremio: a.Stremio, sources: a.sources, log: a.Log, playback: a.Playback,
		warm: a.warm, predictions: a.predictions, speedCache: a.speedCache, line: a.line, audio: a.audio, onUpdate: a.onTestUpdate,
		watched: func(typ, id string) *bool {
			if a.UI == nil {
				return nil
			}
			return a.UI.Showing(typ, id)
		}}
	t = NewSpeedTest(deps, typ, id, answerEarly, a.history.WasSlow(id))
	a.removeTest(id)
	a.tests[id] = t
	a.order = append(a.order, id)
	// Forget the oldest finished tests (each holds its source list and speed samples).
	var finished []string
	for _, x := range a.order {
		if !a.tests[x].Running {
			finished = append(finished, x)
		}
	}
	for _, old := range finished[:max(0, len(finished)-finishedKeep)] {
		a.removeTest(old)
	}
	return t
}

// Streams is the list for one title, once the test has a first answer.
func (a *App) Streams(typ, id string) []Stream {
	refreshable := a.UI != nil && a.UI.Reachable()
	a.mu.Lock()
	t := a.testFor(typ, id, refreshable)
	a.mu.Unlock()
	// Stremio is open but its list cannot be refreshed: say so, or the list silently stops updating itself.
	off := ""
	if a.UI != nil && !refreshable {
		off = a.UI.OffReason()
	}
	<-t.Answered()
	a.mu.Lock()
	defer a.mu.Unlock()
	rows := PresentStreams(t)
	if off != "" {
		rows = append([]Stream{refreshOffRow(t, off)}, rows...)
	}
	s := &shownList{slow: t.SlowSources(), final: !t.Running, at: time.Now(), round: t.Round}
	if items := t.Items(); len(items) > 0 {
		s.top, s.measured = items[0].C.Hash, measured[items[0].V.Kind]
	}
	t.shown = s
	return rows
}

// onTestUpdate (lock held): Stremio shows the list it got and never asks again, so when the list on screen is
// outdated, reload it in the app: once the test finishes (the list still said "checking"), when a confirmed ✅ pick
// replaces the ⭐, when the top row gets its first measurement, when the sources turn out to be slow, or when a
// longer round starts.
func (a *App) onTestUpdate(t *SpeedTest) {
	if !t.Running && !t.recorded {
		if slow := t.wasSlow(); slow != nil {
			t.recorded = true
			a.history.Record(t.ID, *slow)
		}
	}
	a.refreshIfOutdated(t)
}

func (a *App) refreshIfOutdated(t *SpeedTest) {
	s := t.shown
	if a.UI == nil || s == nil || s.refreshing || s.final || a.Playback.Active() || a.tests[t.ID] != t {
		return
	}
	if !t.Running && (t.Incomplete() || stoppedFromOutside[t.StopReason]) {
		return
	}
	var top *Item
	if items := t.Items(); len(items) > 0 {
		top = &items[0]
	}
	gapOk := time.Since(s.at) >= ms(a.Cfg.RefreshGapMs)
	why := ""
	switch {
	case !t.Running:
		why = "test finished"
	case top != nil && top.C.Hash != s.top && top.V.Kind == "safe" && gapOk:
		why = "better pick"
	case !s.measured && top != nil && measured[top.V.Kind] && gapOk:
		why = "first results"
	case t.SlowSources() && !s.slow && gapOk:
		why = "slow sources"
	case t.Round > s.round && gapOk:
		why = "new round"
	default:
		return
	}
	s.refreshing = true
	go func() {
		defer logPanics(a.Log)
		result := a.UI.Refresh(t.Type, t.ID)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.Log(Entry{"type": "refresh", "id": t.ID, "why": why, "result": result})
		// The app did not answer (busy, timed out): try again in a moment, up to 3 times. Another page open:
		// reopening the title asks for a new list anyway.
		if slices.Contains([]string{"refreshed", "not on a details page", "showing another title"}, result) {
			return
		}
		s.refreshing = false
		s.retries++
		if s.retries <= 3 {
			time.AfterFunc(refreshRetry, func() {
				defer logPanics(a.Log)
				a.mu.Lock()
				defer a.mu.Unlock()
				a.refreshIfOutdated(t)
			})
		}
	}()
}

// ChangeSettings: earlier lists were ranked with the old settings, so titles are tested again (measured speeds stay
// cached, so it is quick) and the list open in Stremio is reloaded.
func (a *App) ChangeSettings(form url.Values) SettingsValues {
	a.mu.Lock()
	defer a.mu.Unlock()
	values := a.settings.Update(form)
	var last *SpeedTest
	if len(a.order) > 0 {
		last = a.tests[a.order[len(a.order)-1]]
	}
	for _, t := range a.tests {
		t.finish("settings changed")
	}
	a.tests, a.order = map[string]*SpeedTest{}, nil
	a.Log(Entry{"type": "settings", "values": values})
	if last != nil && a.UI != nil {
		go func() {
			defer logPanics(a.Log)
			result := a.UI.Refresh(last.Type, last.ID)
			a.Log(Entry{"type": "refresh", "id": last.ID, "why": "settings changed", "result": result})
		}()
	}
	return values
}

func (a *App) OnPlaybackStart() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.tests {
		t.finish("you started playing")
	}
	a.warm.DropAll()
}

// ServeHTTP: Stremio reads the manifest, logo and lists from any origin. The log (what you watch) and the settings
// are private: no CORS, saving only from FastPick's own page, and only for requests addressed to this PC by name (a
// website re-pointing its own domain at 127.0.0.1, "DNS rebinding", would otherwise count as same-origin).
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	send := func(code int, body any, typ string, shared bool) {
		if shared {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Headers", "*")
		} else {
			w.Header().Set("X-Frame-Options", "DENY")
		}
		w.Header().Set("Content-Type", typ)
		w.WriteHeader(code)
		switch b := body.(type) {
		case string:
			_, _ = io.WriteString(w, b)
		case []byte:
			_, _ = w.Write(b)
		default:
			_ = json.NewEncoder(w).Encode(b)
		}
	}
	const jsonType, htmlType, textType = "application/json", "text/html; charset=utf-8", "text/plain; charset=utf-8"
	if !localHost.MatchString(r.Host) {
		send(http.StatusForbidden, map[string]string{"err": "forbidden"}, jsonType, false)
		return
	}
	path := r.URL.Path
	switch {
	case r.Method == http.MethodOptions:
		send(http.StatusNoContent, "", jsonType, true)
	case path == "/manifest.json":
		send(http.StatusOK, a.Manifest(r.Host), jsonType, true)
	case path == "/logo.png" && a.Logo != nil:
		send(http.StatusOK, a.Logo, "image/png", true)
	case path == "/configure":
		if r.Method != http.MethodPost {
			a.mu.Lock()
			values := a.settings.Values()
			a.mu.Unlock()
			send(http.StatusOK, ConfigurePage(values, false), htmlType, false)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			send(http.StatusForbidden, "Settings can only be saved from this page.", textType, false)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 10001))
		if len(body) > 10000 {
			send(http.StatusRequestEntityTooLarge, "Too much to save.", textType, false)
			return
		}
		form, _ := url.ParseQuery(string(body))
		send(http.StatusOK, ConfigurePage(a.ChangeSettings(form), true), htmlType, false)
	case path == "/log":
		b, _ := os.ReadFile(a.LogFile)
		send(http.StatusOK, b, textType, false)
	default:
		m := streamRoute.FindStringSubmatch(path)
		if m == nil {
			send(http.StatusNotFound, map[string]string{"err": "not found"}, jsonType, true)
			return
		}
		// A list request starts torrent downloads, so web pages other than Stremio's may not ask for one.
		if origin := r.Header.Get("Origin"); origin != "" && !stremioOrigin.MatchString(origin) {
			send(http.StatusForbidden, map[string]string{"err": "only Stremio may ask for lists"}, jsonType, true)
			return
		}
		id := m[2] // (already decoded by Go's URL parser)
		if !validID.MatchString(id) {
			send(http.StatusNotFound, map[string]string{"err": "not found"}, jsonType, true)
			return
		}
		send(http.StatusOK, map[string]any{"streams": a.Streams(m[1], id), "cacheMaxAge": 0}, jsonType, true)
	}
}

// Listen starts the server on 127.0.0.1 (port 0: any free port) and returns the port.
func (a *App) Listen(port int) (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return 0, err
	}
	a.server = &http.Server{Handler: a}
	go func() {
		if err := a.server.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			a.Log(Entry{"type": "error", "err": "server stopped: " + err.Error()})
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func (a *App) Close() {
	a.mu.Lock()
	for _, t := range a.tests {
		t.finish("shutting down")
	}
	a.warm.DropAll()
	a.mu.Unlock()
	if a.server != nil {
		_ = a.server.Close()
	}
}
