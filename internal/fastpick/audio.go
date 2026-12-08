package fastpick

import "sync"

const (
	maxProbes  = 2   // at once; each makes Stremio's ffprobe read the file's header
	audioBonus = 1e4 // quality-score bonus that puts every source with the language above all without it
)

// AudioCheck checks the audio language chosen in the settings. The add-on's title gives a hint for every source;
// files FastPick downloads anyway (while speed-testing) are probed through Stremio's server for their real tracks.
// Per file, not per torrent: episodes of a season pack can have different audio. Guarded by the app's lock.
type AudioCheck struct {
	mu       *sync.Mutex
	stremio  *StremioServer
	settings *Settings
	tracks   map[string]map[string]bool // file key -> languages
	pending  map[string]bool
}

func NewAudioCheck(mu *sync.Mutex, stremio *StremioServer, settings *Settings) *AudioCheck {
	return &AudioCheck{mu: mu, stremio: stremio, settings: settings, tracks: map[string]map[string]bool{}, pending: map[string]bool{}}
}

func (a *AudioCheck) Lang() string { return a.settings.Values().AudioLang }
func (a *AudioCheck) Mode() string { return a.settings.Values().AudioMode }

func (a *AudioCheck) Short() string {
	if l := LanguageByCode(a.Lang()); l != nil {
		return l.Short
	}
	return ""
}

// Ranks: whether the language changes the ranking (not just the labels).
func (a *AudioCheck) Ranks() bool { return a.Lang() != "" && a.Mode() != "mark" }

func (a *AudioCheck) Probing(c *Candidate) bool { return a.pending[c.fileKey()] }

// Status: "yes" (probed), "no" (probed: other languages only), "likely" (title hint), "unknown"; "" with no language set.
func (a *AudioCheck) Status(c *Candidate) string {
	lang := a.Lang()
	if lang == "" {
		return ""
	}
	if probed := a.tracks[c.fileKey()]; len(probed) > 0 {
		if probed[lang] {
			return "yes"
		}
		return "no"
	}
	if TitleLanguages(c.Text)[lang] {
		return "likely"
	}
	return "unknown"
}

// Bonus is added to the quality score: "prefer"/"only" rank sources with the language first, and drop ones proven
// without it.
func (a *AudioCheck) Bonus(c *Candidate) float64 {
	s := a.Status(c)
	if s == "" || a.Mode() == "mark" {
		return 0
	}
	switch s {
	case "yes", "likely":
		return audioBonus
	case "no":
		return -audioBonus
	}
	return 0
}

// Filter for "only": the sources that have (or probably have) the language, or all of them when none does.
func (a *AudioCheck) Filter(cands []*Candidate) []*Candidate {
	if a.Mode() != "only" || a.Lang() == "" {
		return cands
	}
	var ok []*Candidate
	for _, c := range cands {
		if s := a.Status(c); s == "yes" || s == "likely" {
			ok = append(ok, c)
		}
	}
	if len(ok) == 0 {
		return cands
	}
	return ok
}

// Probe checks a file whose torrent is downloading right now (never revives a removed one; see StremioServer).
func (a *AudioCheck) Probe(c *Candidate) {
	key := c.fileKey()
	if a.Lang() == "" || a.tracks[key] != nil || a.pending[key] || len(a.pending) >= maxProbes {
		return
	}
	a.pending[key] = true
	go func() {
		tracks, ok := a.stremio.ProbeAudio(c.Hash, c.Idx)
		a.mu.Lock()
		defer a.mu.Unlock()
		if ok {
			a.tracks[key] = TrackLanguages(tracks)
		}
		delete(a.pending, key)
	}()
}
