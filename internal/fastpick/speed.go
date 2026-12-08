package fastpick

import (
	"encoding/json"
	"math"
	"os"
	"sync"
	"time"
)

// LowerBound turns the engine's speedometer into a safe estimate: the average of the last 3 readings. Early on it
// reads below the sustained speed (peers are still being added), so it is a lower bound. Some swarms burst and then
// choke us (seen: 0.9 -> 0.3 MB/s), so when speed is falling the lowest recent reading is used. ok=false: too few.
func LowerBound(speeds []float64, minSamples int) (lb float64, ok bool) {
	if len(speeds) < minSamples || len(speeds) == 0 {
		return 0, false
	}
	last3 := speeds[max(0, len(speeds)-3):]
	if last3[len(last3)-1] < 0.7*maxOf(speeds) {
		return minOf(last3), true
	}
	return avg(last3), true
}

func avg(xs []float64) float64 {
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / math.Max(1, float64(len(xs)))
}

func maxOf(xs []float64) float64 {
	m := math.Inf(-1)
	for _, x := range xs {
		m = math.Max(m, x)
	}
	return m
}

func minOf(xs []float64) float64 {
	m := math.Inf(1)
	for _, x := range xs {
		m = math.Min(m, x)
	}
	return m
}

// Run is one measurement of one file: either "parallel" (sharing the line with other tests) or "solo" (alone).
type Run struct {
	Start   time.Time
	FirstDl time.Time // zero: no data yet
	Speeds  []float64
	Done    bool
}

func NewRun() *Run { return &Run{Start: time.Now()} }

func (r *Run) Record(s *TorrentStats) {
	if r.FirstDl.IsZero() && s != nil && s.DownloadSpeed > 0 {
		r.FirstDl = time.Now()
	}
	if !r.FirstDl.IsZero() {
		speed := 0.0
		if s != nil {
			speed = s.DownloadSpeed
		}
		r.Speeds = append(r.Speeds, speed)
	}
}

func (r *Run) HasData() bool { return !r.FirstDl.IsZero() }

func (r *Run) SilentFor(d time.Duration) bool { return r.FirstDl.IsZero() && time.Since(r.Start) > d }

// LineCapacity is the most this internet line has delivered (all tests together). Remembered across tests and
// restarts, so a file that needs more than the line can ever give is not worth a solo test. 0 = not known yet.
type LineCapacity struct {
	file string
	mu   sync.Mutex
	cap  float64
}

func NewLineCapacity(file string) *LineCapacity {
	l := &LineCapacity{file: file}
	if b, err := os.ReadFile(file); file != "" && err == nil {
		var saved struct {
			LineCap float64 `json:"lineCap"`
		}
		if json.Unmarshal(b, &saved) == nil {
			l.cap = saved.LineCap
		}
	}
	return l
}

func (l *LineCapacity) Observe(bytesPerSec float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if bytesPerSec <= l.cap*1.05 {
		return
	}
	l.cap = bytesPerSec
	if l.file != "" {
		b, _ := json.Marshal(map[string]float64{"lineCap": math.Round(l.cap)})
		_ = os.WriteFile(l.file, b, 0o644)
	}
}

// CanReach: can a file needing `need` bytes/s (with margin) be confirmed on this line? Unknown capacity: assume yes.
func (l *LineCapacity) CanReach(need float64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cap == 0 || need <= l.cap*1.1
}

// SpeedCache holds solo results of recently tested torrents, so reopening a title (or a season pack shared by several
// episodes) can answer instantly.
type SpeedCache struct {
	ttl     time.Duration
	entries map[string]*CachedSpeed
}

type CachedSpeed struct {
	LB    float64
	Alone bool
	At    time.Time
}

func NewSpeedCache(ttl time.Duration) *SpeedCache {
	return &SpeedCache{ttl: ttl, entries: map[string]*CachedSpeed{}}
}

func (c *SpeedCache) Get(hash string) *CachedSpeed {
	e := c.entries[hash]
	if e != nil && time.Since(e.At) > c.ttl {
		delete(c.entries, hash)
		return nil
	}
	return e
}

// Set: a speed measured while sharing the line is a floor, so it is final only when it was already fast enough.
func (c *SpeedCache) Set(hash string, lb float64, alone bool) {
	c.entries[hash] = &CachedSpeed{LB: lb, Alone: alone, At: time.Now()}
}
