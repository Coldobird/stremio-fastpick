package fastpick

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"time"
)

// AudioModes: what to do with sources that have the chosen audio language, in the order the page lists them.
var AudioModes = []struct{ Key, Label string }{
	{"mark", "Just show which ones have it"},
	{"prefer", "Put them first"},
	{"only", "Show only those"},
}

// SettingsValues are changed from the add-on's Configure page in Stremio.
type SettingsValues struct {
	AudioLang string `json:"audioLang"`
	AudioMode string `json:"audioMode"`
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
	out := SettingsValues{AudioMode: "prefer"}
	if LanguageByCode(v.AudioLang) != nil {
		out.AudioLang = v.AudioLang
	}
	for _, m := range AudioModes {
		if m.Key == v.AudioMode {
			out.AudioMode = v.AudioMode
		}
	}
	return out
}

// Update applies what the Configure page sent and saves it.
func (s *Settings) Update(form url.Values) SettingsValues {
	v := s.values
	if form.Has("audioLang") {
		v.AudioLang = form.Get("audioLang")
	}
	if form.Has("audioMode") {
		v.AudioMode = form.Get("audioMode")
	}
	s.values = validSettings(v)
	if s.file != "" {
		b, _ := json.MarshalIndent(s.values, "", "  ")
		_ = os.WriteFile(s.file, b, 0o644)
	}
	return s.values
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
