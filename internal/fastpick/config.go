// Package fastpick is the FastPick Stremio add-on: it takes torrent add-ons' results, measures each torrent's real
// download speed through Stremio's own streaming server, and lists first the best quality that will not buffer.
package fastpick

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Config: built-in defaults < config.json < what tests set. Times are in seconds or milliseconds as named.
type Config struct {
	Port              int       `json:"port"`
	StremioServer     string    `json:"stremioServer"`
	TorrentioURL      string    `json:"torrentioUrl"`
	CinemetaURL       string    `json:"cinemetaUrl"`
	TorrentioConfig   string    `json:"torrentioConfig"`
	MaxHeight         int       `json:"maxHeight"`
	VisibleMbpsAt1080 float64   `json:"visibleMbpsAt1080"`
	AssumeMbps        float64   `json:"assumeMbps"`
	ProbeBest         int       `json:"probeBest"`
	ProbeLight        int       `json:"probeLight"`
	MinSamples        int       `json:"minSamples"`
	Margin            float64   `json:"margin"`
	TickMs            float64   `json:"tickMs"`
	ParallelSec       float64   `json:"parallelSec"`
	ParallelMaxSec    float64   `json:"parallelMaxSec"`
	SoloMinSamples    int       `json:"soloMinSamples"`
	SoloMaxSamples    int       `json:"soloMaxSamples"`
	SoloGiveUpRatio   float64   `json:"soloGiveUpRatio"`
	FirstAnswerMs     float64   `json:"firstAnswerMs"`
	DeadSeconds       float64   `json:"deadSeconds"`
	SessionMaxSec     float64   `json:"sessionMaxSec"`
	LongTestMaxSec    float64   `json:"longTestMaxSec"`  // while the title's page stays open in Stremio, testing goes on in longer rounds up to this
	SoloMaxRoundSec   float64   `json:"soloMaxRoundSec"` // longest a file is tested alone in one round
	WarmSeconds       float64   `json:"warmSeconds"`
	AutoRefresh       bool      `json:"autoRefresh"`  // refresh the list in the Stremio desktop app (uses its debug port, see README)
	RefreshGapMs      float64   `json:"refreshGapMs"` // least time between refreshes of the list in the Stremio app
	CacheMs           float64   `json:"cacheMs"`
	SpeedCacheMs      float64   `json:"speedCacheMs"` // a measured speed is reused this long (the home internet gets busier or quieter)
	CheckSeconds      float64   `json:"checkSeconds"`
	ScrapeTimeoutMs   float64   `json:"scrapeTimeoutMs"`
	Trackers          []Tracker `json:"trackers"` // UDP trackers asked for live seeder counts
}

// Tracker is written as ["host", port] in config.json.
type Tracker struct {
	Host string
	Port int
}

func (t *Tracker) UnmarshalJSON(b []byte) error {
	var pair []any
	if err := json.Unmarshal(b, &pair); err != nil || len(pair) != 2 {
		return fmt.Errorf("a tracker is [\"host\", port]")
	}
	host, ok := pair[0].(string)
	port, ok2 := pair[1].(float64)
	if !ok || !ok2 {
		return fmt.Errorf("a tracker is [\"host\", port]")
	}
	*t = Tracker{host, int(port)}
	return nil
}

func Defaults() Config {
	return Config{
		Port: 7777, StremioServer: "http://127.0.0.1:11470", TorrentioURL: "https://torrentio.strem.fun", CinemetaURL: "https://v3-cinemeta.strem.io",
		MaxHeight: 1080, VisibleMbpsAt1080: 8, AssumeMbps: 8, ProbeBest: 3, ProbeLight: 3, MinSamples: 3, Margin: 2.0, TickMs: 1000,
		ParallelSec: 5, ParallelMaxSec: 10, SoloMinSamples: 3, SoloMaxSamples: 10, SoloGiveUpRatio: 0.6, FirstAnswerMs: 15000,
		DeadSeconds: 12, SessionMaxSec: 150, LongTestMaxSec: 900, SoloMaxRoundSec: 120, WarmSeconds: 90, AutoRefresh: true,
		RefreshGapMs: 8000, CacheMs: 600000, SpeedCacheMs: 600000, CheckSeconds: 300, ScrapeTimeoutMs: 2500,
		Trackers: []Tracker{{"tracker.opentrackr.org", 1337}, {"open.stealth.si", 80}, {"tracker.torrent.eu.org", 451},
			{"open.demonii.com", 1337}, {"explodie.org", 6969}, {"tracker.theoks.net", 6969}},
	}
}

// LoadConfig reads config.json in dir over the defaults (a missing file is fine).
func LoadConfig(dir string) (Config, error) {
	cfg := Defaults()
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &cfg)
	}
	if err != nil {
		return cfg, fmt.Errorf("config.json: %w", err)
	}
	return cfg, nil
}

func ms(v float64) time.Duration  { return time.Duration(v * float64(time.Millisecond)) }
func sec(v float64) time.Duration { return time.Duration(v * float64(time.Second)) }
