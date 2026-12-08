package fastpick

import (
	"encoding/csv"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Background monitors: playback detection, streaming-server watchdog, prediction self-check.

// commandOutput runs a program without a window; ok=false if it failed.
func commandOutput(name string, args ...string) (string, bool) {
	b, err := HiddenCommand(name, args...).Output()
	return string(b), err == nil
}

// runFor runs cmd, stopping it after d (a hung helper must not hold up what waits for it).
func runFor(cmd *exec.Cmd, d time.Duration) {
	if cmd.Start() != nil {
		return
	}
	t := time.AfterFunc(d, func() { _ = cmd.Process.Kill() })
	_ = cmd.Wait()
	t.Stop()
}

// processes: image name (lower case) -> pids, from tasklist.
func processes(filter ...string) map[string][]int {
	args := []string{"/FO", "CSV", "/NH"}
	if len(filter) > 0 {
		args = append(args, "/FI", filter[0])
	}
	out, ok := commandOutput("tasklist", args...)
	if !ok {
		return nil
	}
	r := csv.NewReader(strings.NewReader(out))
	r.FieldsPerRecord = -1 // ("INFO: No tasks are running..." when nothing matches)
	rows, _ := r.ReadAll()
	procs := map[string][]int{}
	for _, r := range rows {
		if len(r) >= 2 {
			pid, _ := strconv.Atoi(r[1])
			procs[strings.ToLower(r[0])] = append(procs[strings.ToLower(r[0])], pid)
		}
	}
	return procs
}

// PlaybackMonitor: Stremio's player (mpv inside stremio-shell-ng.exe) streams from the local server over a
// long-lived connection. Only player processes count: the Stremio UI (msedgewebview2) keeps idle keep-alive
// connections open while browsing.
type PlaybackMonitor struct {
	ServerPort int
	OnStart    func()
	Log        func(Entry)
	active     atomic.Bool
	streak     int
	playerPids map[int]bool
	polls      int
	warned     bool
}

var (
	players = []string{"stremio-shell-ng.exe", "stremio.exe", "mpv.exe", "vlc.exe", "mpc-hc64.exe", "mpc-be64.exe"}
	// macOS / Linux process names (lsof shows them without ".exe", sometimes cut to 9 characters)
	unixPlayers = regexp.MustCompile(`(?i)^(stremio|mpv|vlc|iina)`)
	notPlayer   = regexp.MustCompile(`(?i)^stremio-r|server|runtime|node`)
)

func (p *PlaybackMonitor) Active() bool { return p.active.Load() }

func (p *PlaybackMonitor) Start(every time.Duration) {
	go func() {
		for range time.Tick(every) {
			p.poll()
		}
	}()
}

func (p *PlaybackMonitor) poll() {
	defer logPanics(p.Log)
	var pids []int
	var ok bool
	if runtime.GOOS == "windows" {
		pids, ok = p.windowsPlayers()
	} else {
		pids, ok = p.unixPlayers()
	}
	if !ok {
		return
	}
	if len(pids) > 0 {
		p.streak++
	} else {
		p.streak = 0
	}
	now := p.streak >= 2
	if now && !p.active.Swap(now) {
		slices.Sort(pids)
		p.Log(Entry{"type": "playback", "pids": slices.Compact(pids)})
		p.OnStart()
	} else if !now {
		p.active.Store(false)
	}
}

// windowsPlayers: player processes connected to the streaming server (ok=false: could not tell).
func (p *PlaybackMonitor) windowsPlayers() ([]int, bool) {
	if p.polls%5 == 0 { // processes rarely change: refresh every 5th poll
		if procs := processes(); procs != nil {
			p.playerPids = map[int]bool{}
			for _, name := range players {
				for _, pid := range procs[name] {
					p.playerPids[pid] = true
				}
			}
		}
	}
	p.polls++
	out, ok := commandOutput("netstat", "-ano", "-p", "TCP")
	if !ok {
		return nil, false
	}
	var pids []int
	suffix := ":" + strconv.Itoa(p.ServerPort)
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 5 && f[3] == "ESTABLISHED" && strings.HasSuffix(f[2], suffix) {
			if pid, _ := strconv.Atoi(f[4]); p.playerPids[pid] {
				pids = append(pids, pid)
			}
		}
	}
	return pids, true
}

// unixPlayers: lsof -F lists "p<pid>" then "c<command>" for each process with an established connection to the
// server. Without lsof, playback cannot be detected: logged once, and testing goes on as if nothing played.
func (p *PlaybackMonitor) unixPlayers() ([]int, bool) {
	b, err := exec.Command("lsof", "-nP", "-iTCP@127.0.0.1:"+strconv.Itoa(p.ServerPort), "-sTCP:ESTABLISHED", "-Fpc").Output()
	if errors.Is(err, exec.ErrNotFound) {
		if !p.warned {
			p.warned = true
			p.Log(Entry{"type": "error", "err": "lsof is not installed: FastPick cannot tell when you start playing"})
		}
		return nil, false
	}
	// (lsof exits with an error, and prints nothing, when nothing is connected)
	var pids []int
	pid := 0
	for _, line := range strings.Split(string(b), "\n") {
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		// (the streaming server itself, "stremio-runtime" or node, is not a player)
		case strings.HasPrefix(line, "c") && unixPlayers.MatchString(line[1:]) && !notPlayer.MatchString(line[1:]):
			pids = append(pids, pid)
		}
	}
	return pids, true
}

// ServerWatchdog: stremio-runtime has died on its own several times while the app stayed open (every stream then
// fails). If the app is running but the server is gone, it starts it exactly the way the Windows app does.
type ServerWatchdog struct {
	Stremio    *StremioServer
	StremioDir string
	Log        func(Entry)
	OutFile    string // where the restarted server's own output goes (to find out why it dies)
	downChecks int
	lastStart  time.Time
}

// Start: Windows only (it restarts the server the way stremio-shell-ng starts it).
func (w *ServerWatchdog) Start(every time.Duration) {
	if runtime.GOOS != "windows" || w.StremioDir == "" {
		return
	}
	go func() {
		for range time.Tick(every) { // (a check can take ~8 s when the server hangs; ticks never overlap)
			w.check()
		}
	}()
}

func (w *ServerWatchdog) check() {
	defer logPanics(w.Log)
	if w.Stremio.IsUp() {
		w.downChecks = 0
		return
	}
	w.downChecks++
	if w.downChecks < 2 || time.Since(w.lastStart) < 30*time.Second {
		return
	}
	procs := processes()
	if procs["stremio-shell-ng.exe"] == nil || procs["stremio-runtime.exe"] != nil {
		return // app closed, or server still starting
	}
	w.lastStart = time.Now()
	cmd := HiddenCommand(filepath.Join(w.StremioDir, "stremio-runtime.exe"), filepath.Join(w.StremioDir, "server.js"))
	cmd.Dir = w.StremioDir
	if w.OutFile != "" {
		if f, err := os.OpenFile(w.OutFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			cmd.Stdout, cmd.Stderr = f, f
			defer f.Close()
		}
	}
	if err := cmd.Start(); err != nil {
		w.Log(Entry{"type": "watchdog", "action": "could not start stremio-runtime", "err": err.Error()})
		return
	}
	w.Log(Entry{"type": "watchdog", "action": "restarted stremio-runtime", "pid": cmd.Process.Pid})
	go func() {
		err := cmd.Wait()
		w.Log(Entry{"type": "watchdog", "action": "stremio-runtime exited", "code": cmd.ProcessState.ExitCode(), "err": errString(err)})
	}()
}

func errString(err error) any {
	if err == nil {
		return nil
	}
	return err.Error()
}

// SelfCheck: when a predicted torrent is actually played, compare real download progress with what playback needs.
type SelfCheck struct {
	Stremio     *StremioServer
	Mu          *sync.Mutex // guards Predictions
	Predictions map[string]*Prediction
	Playback    Playback
	Cfg         Config
	Log         func(Entry)
	watching    map[string]*watch
}

type watch struct {
	startAt time.Time
	startDl float64
	samples [][2]float64 // seconds since start, bytes downloaded since start
}

func (c *SelfCheck) Start(every time.Duration) {
	c.watching = map[string]*watch{}
	go func() {
		for range time.Tick(every) {
			c.check()
		}
	}()
}

func (c *SelfCheck) check() {
	defer logPanics(c.Log)
	stats := c.Stremio.AllStats()
	if stats == nil {
		return
	}
	c.Mu.Lock()
	defer c.Mu.Unlock()
	now := time.Now()
	if c.Playback.Active() && len(c.watching) == 0 {
		var hashes []string
		for h := range c.Predictions {
			if s := stats[h]; s != nil && s.DownloadSpeed > 30000 {
				hashes = append(hashes, h)
			}
		}
		sort.Slice(hashes, func(i, j int) bool { return stats[hashes[i]].DownloadSpeed > stats[hashes[j]].DownloadSpeed })
		if len(hashes) > 0 {
			c.watching[hashes[0]] = &watch{startAt: now, startDl: stats[hashes[0]].Downloaded}
		}
	}
	for hash, w := range c.watching {
		p, e := c.Predictions[hash], stats[hash]
		t := now.Sub(w.startAt).Seconds()
		if e != nil {
			w.samples = append(w.samples, [2]float64{t, e.Downloaded - w.startDl})
		}
		if e != nil && c.Playback.Active() && t < c.Cfg.CheckSeconds {
			continue
		}
		if len(w.samples) > 3 && p != nil {
			last := w.samples[len(w.samples)-1]
			worstLead := math.Inf(1) // downloaded since start must stay ahead of bitrate * time
			for _, s := range w.samples {
				worstLead = math.Min(worstLead, s[1]-p.Required*s[0])
			}
			actual := last[1] / last[0]
			var ratio any
			if p.LB != 0 {
				ratio = math.Round(actual/p.LB*100) / 100
			}
			c.Log(Entry{"type": "check", "id": p.ID, "title": p.Title, "predictedSafe": p.Safe, "predictedLB": math.Round(p.LB),
				"required": math.Round(p.Required), "actualAvg": math.Round(actual), "ratioActualToPredicted": ratio,
				"keptUp": worstLead >= 0, "seconds": math.Round(t)})
		}
		delete(c.Predictions, hash)
		delete(c.watching, hash)
	}
	for hash, p := range c.Predictions {
		if c.watching[hash] == nil && now.Sub(p.At) > 30*time.Minute {
			delete(c.Predictions, hash)
		}
	}
}
