package fastpick

import (
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// AudioModes: what to do with sources that have the chosen audio language, in the order the page lists them.
var AudioModes = []struct{ Key, Label string }{
	{"mark", "Just show which ones have it"},
	{"prefer", "Put them first"},
	{"only", "Show only those"},
}

const MaxSources = 5

// SettingsValues are changed from the add-on's Configure page in Stremio. Sources: torrent add-ons to read
// (empty: Torrentio).
type SettingsValues struct {
	AudioLang string   `json:"audioLang"`
	AudioMode string   `json:"audioMode"`
	Sources   []string `json:"sources"`
}

// Settings are saved in settings.json. Guarded by the app's lock.
type Settings struct {
	file   string
	values SettingsValues
}

func NewSettings(file string) *Settings {
	saved := SettingsValues{AudioMode: "prefer"}
	if b, err := os.ReadFile(file); file != "" && err == nil {
		_ = json.Unmarshal(b, &saved)
	}
	return &Settings{file: file, values: validSettings(saved)}
}

func (s *Settings) Values() SettingsValues { return s.values }

// validSettings: unknown values fall back to the defaults.
func validSettings(v SettingsValues) SettingsValues {
	out := SettingsValues{AudioMode: "prefer", Sources: []string{}}
	if LanguageByCode(v.AudioLang) != nil {
		out.AudioLang = v.AudioLang
	}
	for _, m := range AudioModes {
		if m.Key == v.AudioMode {
			out.AudioMode = v.AudioMode
		}
	}
	seen := map[string]bool{}
	for _, l := range v.Sources {
		if base := AddonBase(l, true); base != "" && !seen[base] && len(out.Sources) < MaxSources {
			seen[base] = true
			out.Sources = append(out.Sources, base)
		}
	}
	return out
}

// Update applies what the Configure page sent (sources as text: one link per line) and saves it.
func (s *Settings) Update(form url.Values) SettingsValues {
	v := s.values
	if form.Has("audioLang") {
		v.AudioLang = form.Get("audioLang")
	}
	if form.Has("audioMode") {
		v.AudioMode = form.Get("audioMode")
	}
	if form.Has("sources") {
		v.Sources = strings.Fields(form.Get("sources"))
	}
	s.values = validSettings(v)
	if s.file != "" {
		b, _ := json.MarshalIndent(s.values, "", "  ")
		_ = os.WriteFile(s.file, b, 0o644)
	}
	return s.values
}

var trailingManifest = regexp.MustCompile(`/manifest\.json$`)

// AddonBase is an add-on's base address from a link to it: a pasted ".../manifest.json" link (with the add-on's own
// settings) works. "" for anything else; http only if allowHttp.
func AddonBase(link string, allowHTTP bool) string {
	trimmed := strings.TrimRight(trailingManifest.ReplaceAllString(strings.TrimSpace(link), ""), "/")
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || !(u.Scheme == "https" || allowHTTP && u.Scheme == "http") {
		return ""
	}
	return strings.TrimRight(u.String(), "/")
}

// ShowHistory remembers which shows had slow sources last time, so the next episode can warn right away.
// Saved in a small JSON file. Guarded by the app's lock.
type ShowHistory struct {
	file  string
	shows map[string]historyEntry
}

type historyEntry struct {
	Slow bool  `json:"slow"`
	At   int64 `json:"at"` // ms since 1970
}

const historyKeep = 30 * 24 * time.Hour // a month: swarms change

func NewShowHistory(file string) *ShowHistory {
	h := &ShowHistory{file: file, shows: map[string]historyEntry{}}
	if b, err := os.ReadFile(file); file != "" && err == nil {
		_ = json.Unmarshal(b, &h.shows)
	}
	return h
}

// showOf: "tt0200276:4:10" -> "tt0200276"
func showOf(id string) string { return strings.Split(id, ":")[0] }

func (h *ShowHistory) WasSlow(id string) bool {
	e, ok := h.shows[showOf(id)]
	return ok && e.Slow && time.Since(time.UnixMilli(e.At)) < historyKeep
}

func (h *ShowHistory) Record(id string, slow bool) {
	h.shows[showOf(id)] = historyEntry{slow, time.Now().UnixMilli()}
	for show, e := range h.shows {
		if time.Since(time.UnixMilli(e.At)) >= historyKeep {
			delete(h.shows, show) // too old to use
		}
	}
	if h.file != "" {
		b, _ := json.Marshal(h.shows)
		_ = os.WriteFile(h.file, b, 0o644)
	}
}
