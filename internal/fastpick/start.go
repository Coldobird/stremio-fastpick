package fastpick

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const logMaxBytes = 5 << 20 // then the log starts over (the previous one is kept as fastpick-log.old.jsonl)

// NewLog appends JSON lines (with the time) to file. A log that cannot be written (read-only folder) never stops
// FastPick.
func NewLog(file string) func(Entry) {
	var mu sync.Mutex
	return func(e Entry) {
		line := map[string]any{"at": time.Now().UTC().Format("2006-01-02T15:04:05.000Z")}
		for k, v := range e {
			line[k] = v
		}
		b, err := json.Marshal(line)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if st, err := os.Stat(file); err == nil && st.Size() > logMaxBytes {
			_ = os.Rename(file, strings.Replace(file, ".jsonl", ".old.jsonl", 1))
		}
		if f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = f.Write(append(b, '\n'))
			f.Close()
		}
	}
}

// Start runs FastPick with its files (config, settings, log, state) in dir.
// Manifest: http://127.0.0.1:7777/manifest.json
func Start(dir, version string, logo []byte) (*App, error) {
	logFile := filepath.Join(dir, "fastpick-log.jsonl")
	log := NewLog(logFile)
	cfg, err := LoadConfig(dir)
	if err != nil {
		log(Entry{"type": "error", "err": err.Error()})
		return nil, err
	}
	var app *App
	u, _ := url.Parse(cfg.StremioServer)
	port, _ := strconv.Atoi(u.Port())
	playback := &PlaybackMonitor{ServerPort: port, Log: log, OnStart: func() { app.OnPlaybackStart() }}
	var ui UI
	if cfg.AutoRefresh {
		ui = NewStremioUI()
	}
	app = NewApp(AppOptions{Cfg: cfg, Version: version, Log: log, Playback: playback, LogFile: logFile, Logo: logo, UI: ui,
		StateFile: filepath.Join(dir, "fastpick-state.json"), SettingsFile: filepath.Join(dir, "settings.json"),
		HistoryFile: filepath.Join(dir, "show-history.json")})
	if _, err := app.Listen(cfg.Port); err != nil {
		log(Entry{"type": "error", "err": err.Error()})
		return nil, err
	}
	playback.Start(2 * time.Second)
	stremioDir := ""
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		stremioDir = filepath.Join(la, "Programs", "Stremio")
	}
	(&ServerWatchdog{Stremio: app.Stremio, StremioDir: stremioDir, Log: log, OutFile: filepath.Join(dir, "stremio-runtime.log")}).Start(5 * time.Second)
	(&SelfCheck{Stremio: app.Stremio, Mu: &app.mu, Predictions: app.predictions, Playback: playback, Cfg: cfg, Log: log}).Start(5 * time.Second)
	return app, nil
}
