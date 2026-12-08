package fastpick

// Test harness: FastPick runs for real against HTTP fakes of Stremio's server and the torrent add-ons, with fast
// timings. Tests drive it only through FastPick's HTTP endpoints and the fakes' own controls.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func hashOf(n int) string { return fmt.Sprintf("%040x", n) }

// Row is one entry of a stream list, as Stremio receives it.
type Row map[string]any

func (r Row) str(key string) string { s, _ := r[key].(string); return s }

func (r Row) Name() string  { return r.str("name") }
func (r Row) Title() string { return r.str("title") }
func (r Row) Has(key string) bool {
	_, ok := r[key]
	return ok && r[key] != nil && r[key] != ""
}

// Line is the n-th line of the row's title (the file name is line 1, the verdict line 0).
func (r Row) Line(n int) string {
	lines := strings.Split(r.Title(), "\n")
	if n < len(lines) {
		return lines[n]
	}
	return ""
}

// StreamList is what FastPick answered for a title.
type StreamList struct {
	Rows  []Row
	Files []Row // the rows that are torrents
	Ms    int64 // how long the answer took
}

func NewStreamList(rows []Row, ms int64) *StreamList {
	l := &StreamList{Rows: rows, Ms: ms}
	for _, r := range rows {
		if r.Has("infoHash") {
			l.Files = append(l.Files, r)
		}
	}
	return l
}

func (l *StreamList) Pick() Row { return l.Files[0] }

// Row is the torrent row for a file name.
func (l *StreamList) Row(name string) Row {
	for _, r := range l.Files {
		if r.Line(1) == name {
			return r
		}
	}
	return nil
}

func (l *StreamList) Verdict(name string) string { return l.Row(name).Line(0) }

// FileNames of the torrent rows, in list order.
func (l *StreamList) FileNames() []string {
	out := []string{}
	for _, r := range l.Files {
		out = append(out, r.Line(1))
	}
	return out
}

// Expect: assertions with failure messages that stop the test.
type Expect struct{ t *testing.T }

func (e Expect) Match(pattern, s string, msg ...any) {
	e.t.Helper()
	if !regexp.MustCompile(pattern).MatchString(s) {
		e.t.Fatalf("%q does not match /%s/ %s", s, pattern, fmt.Sprint(msg...))
	}
}

func (e Expect) NotMatch(pattern, s string) {
	e.t.Helper()
	if regexp.MustCompile(pattern).MatchString(s) {
		e.t.Fatalf("%q matches /%s/", s, pattern)
	}
}

func (e Expect) True(ok bool, msg ...any) {
	e.t.Helper()
	if !ok {
		e.t.Fatalf("expected true: %s", fmt.Sprint(msg...))
	}
}

func (e Expect) Equal(want, got any, msg ...any) {
	e.t.Helper()
	if !reflect.DeepEqual(want, got) {
		e.t.Fatalf("want %#v, got %#v %s", want, got, fmt.Sprint(msg...))
	}
}

// HarnessOptions: LineCap is the home line's speed in bytes/s (default 6 MB/s); Connected: the Stremio app's debug
// port answers, so FastPick can refresh its list.
type HarnessOptions struct {
	LineCap   float64
	Connected bool
}

// Harness is a home line, a set of torrents for one title, and FastPick talking to them.
type Harness struct {
	t        *testing.T
	Expect   Expect
	Stremio  *FakeStremio
	Addons   *FakeAddons
	App      *FakeStremioApp
	Playback *FakePlayback
	fastpick *App
	port     int
	nextHash int

	mu   sync.Mutex
	logs []Entry
	bg   sync.WaitGroup
}

func NewHarness(t *testing.T, o HarnessOptions) *Harness {
	if o.LineCap == 0 {
		o.LineCap = 6 * MB
	}
	h := &Harness{t: t, Expect: Expect{t}, nextHash: 1, Playback: &FakePlayback{}}
	h.Stremio = NewFakeStremio(o.LineCap)
	h.Addons = NewFakeAddons()
	h.App = NewFakeStremioApp(o.Connected, h.fetchQuietly)
	t.Cleanup(h.Stop)
	return h
}

// Title sets up the add-ons and the swarms for a title. Files get their hashes (a file given a hash keeps it).
func (h *Harness) Title(id string, files []File) []File { return h.TitleDelayed(id, 0, files) }

// TitleDelayed: the add-on takes this long to answer for the title.
func (h *Harness) TitleDelayed(id string, delay time.Duration, files []File) []File {
	out := make([]File, len(files))
	for i, f := range files {
		if f.Hash == "" {
			f.Hash = hashOf(h.nextHash)
			h.nextHash++
		}
		h.Stremio.AddSwarm(f.Hash, SwarmOptions{Cap: f.Cap, Delay: f.Delay, Ramp: f.Ramp, Audio: f.Audio})
		out[i] = f
	}
	h.Addons.SetStreams(id, out, delay)
	return out
}

// Start runs FastPick with fast timings; adjust changes the config further.
func (h *Harness) Start(adjust ...func(*Config)) *Harness {
	cfg := Defaults()
	cfg.Port, cfg.StremioServer, cfg.TorrentioURL, cfg.CinemetaURL = 0, h.Stremio.URL(), h.Addons.URL(), h.Addons.URL()
	cfg.Trackers = nil
	cfg.TickMs, cfg.ParallelSec, cfg.ParallelMaxSec, cfg.DeadSeconds = 40, 0.4, 0.8, 0.5
	cfg.FirstAnswerMs, cfg.SessionMaxSec, cfg.WarmSeconds = 8000, 10, 1
	for _, f := range adjust {
		f(&cfg)
	}
	h.fastpick = NewApp(AppOptions{Cfg: cfg, Log: h.log, Playback: h.Playback, UI: h.App})
	port, err := h.fastpick.Listen(0)
	if err != nil {
		h.t.Fatal(err)
	}
	h.port = port
	return h
}

func (h *Harness) log(e Entry) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append(h.logs, e)
}

// Logs is FastPick's log so far.
func (h *Harness) Logs() []Entry {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Entry(nil), h.logs...)
}

// HasLog: whether an entry of the log satisfies match.
func (h *Harness) HasLog(match func(Entry) bool) bool {
	for _, e := range h.Logs() {
		if match(e) {
			return true
		}
	}
	return false
}

// Logged is FastPick's log for a title: one "request" entry when a test's answer goes out, one "session" entry when
// it ends.
func (h *Harness) Logged(typ, id string) []Entry {
	var out []Entry
	for _, e := range h.Logs() {
		if e["type"] == typ && e["id"] == id {
			out = append(out, e)
		}
	}
	return out
}

func intOf(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

func (h *Harness) baseURL() string { return fmt.Sprintf("http://127.0.0.1:%d", h.port) }

func (h *Harness) streamURL(typ, id string) string {
	return fmt.Sprintf("%s/stream/%s/%s.json", h.baseURL(), typ, url.QueryEscape(id))
}

// FetchList asks FastPick for a title's list, like Stremio does.
func (h *Harness) FetchList(typ, id string) (*StreamList, error) {
	t0 := time.Now()
	r, err := http.Get(h.streamURL(typ, id))
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var body struct {
		Streams []Row `json:"streams"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return nil, err
	}
	return NewStreamList(body.Streams, time.Since(t0).Milliseconds()), nil
}

// fetchQuietly is what the Stremio app does on a refresh (it may run while the test is ending).
func (h *Harness) fetchQuietly(typ, id string) *StreamList {
	l, err := h.FetchList(typ, id)
	if err != nil {
		return NewStreamList(nil, 0)
	}
	return l
}

// Open: you open a title in Stremio (a series episode unless typ is given) and get its list.
func (h *Harness) Open(id string, typ ...string) *StreamList {
	h.t.Helper()
	kind := "series"
	if len(typ) > 0 {
		kind = typ[0]
	}
	h.App.Show(id)
	l, err := h.FetchList(kind, id)
	if err != nil {
		h.t.Fatalf("opening %s: %v", id, err)
	}
	return l
}

// OpenWithoutWaiting: you open a title, and do not wait for its list.
func (h *Harness) OpenWithoutWaiting(id string) {
	h.App.Show(id)
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		_, _ = h.FetchList("series", id)
	}()
}

// Reading: the names of the files whose torrents are still being read (downloaded).
func (h *Harness) Reading(files []File) []string {
	out := []string{}
	for _, f := range files {
		if h.Stremio.Readers(f.Hash) > 0 {
			out = append(out, f.Name)
		}
	}
	return out
}

// Configure is like saving the Configure page.
func (h *Harness) Configure(values map[string]string) {
	h.t.Helper()
	form := url.Values{}
	for k, v := range values {
		form.Set(k, v)
	}
	r, err := http.Post(h.baseURL()+"/configure", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		h.t.Fatal(err)
	}
	defer r.Body.Close()
	html, _ := io.ReadAll(r.Body)
	h.Expect.Match(`Saved`, string(html))
}

// ConfigurePage is the Configure page as you see it.
func (h *Harness) ConfigurePage() string {
	r, err := http.Get(h.baseURL() + "/configure")
	if err != nil {
		h.t.Fatal(err)
	}
	defer r.Body.Close()
	html, _ := io.ReadAll(r.Body)
	return string(html)
}

// WaitFor holds until cond is true; fails instead of hanging.
func (h *Harness) WaitFor(what string, cond func() bool, timeout ...time.Duration) {
	h.t.Helper()
	limit := 5 * time.Second
	if len(timeout) > 0 {
		limit = timeout[0]
	}
	end := time.Now().Add(limit)
	for !cond() {
		if time.Now().After(end) {
			h.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// WaitForLog holds until a log entry satisfies match.
func (h *Harness) WaitForLog(what string, match func(Entry) bool) {
	h.t.Helper()
	h.WaitFor(what, func() bool { return h.HasLog(match) })
}

// Finished waits until the title's latest test is over; returns its "session" entry (why it stopped: "reason").
func (h *Harness) Finished(id string) Entry {
	h.t.Helper()
	ended := func() int { return len(h.Logged("session", id)) }
	h.WaitFor("the test of "+id+" to end", func() bool { return ended() > 0 && ended() == len(h.Logged("request", id)) }, 30*time.Second)
	sessions := h.Logged("session", id)
	return sessions[len(sessions)-1]
}

// Stop shuts everything down.
func (h *Harness) Stop() {
	if h.fastpick != nil {
		h.fastpick.Close()
	}
	h.bg.Wait()
	h.Stremio.Stop()
	h.Addons.Stop()
}

// WebPage is what a web page you happen to have open could do with FastPick (a different origin than FastPick's own).
type WebPage struct {
	port   int
	Origin string
}

func (h *Harness) WebPage() *WebPage {
	return &WebPage{port: h.port, Origin: "https://some-site.example"}
}

func (p *WebPage) get(path, origin, host string) (*http.Response, error) {
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", p.port, path), nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if host != "" {
		req.Host = host
	}
	return http.DefaultClient.Do(req)
}

func (p *WebPage) ReadLog() (*http.Response, error) { return p.get("/log", p.Origin, "") }

func (p *WebPage) SaveSettings(values map[string]string) (*http.Response, error) {
	form := url.Values{}
	for k, v := range values {
		form.Set(k, v)
	}
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/configure", p.port), strings.NewReader(form.Encode()))
	req.Header.Set("Origin", p.Origin)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return http.DefaultClient.Do(req)
}

// ViaOwnDomain is DNS rebinding: the site's own domain name pointed at this PC.
func (p *WebPage) ViaOwnDomain(path string) (int, error) {
	r, err := p.get(path, "", "some-site.example")
	if err != nil {
		return 0, err
	}
	defer r.Body.Close()
	_, _ = io.Copy(io.Discard, r.Body)
	return r.StatusCode, nil
}

// ListAs asks for a title's list the way a page of the given origin (or Stremio's, or none) would.
func (p *WebPage) ListAs(origin, id string) (*http.Response, error) {
	return p.get("/stream/series/"+url.QueryEscape(id)+".json", origin, "")
}

// decodeStreams reads the rows of a list answer.
func decodeStreams(t *testing.T, body []byte) []Row {
	t.Helper()
	var answer struct {
		Streams []Row `json:"streams"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatal(err)
	}
	return answer.Streams
}
