package fastpick

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sources is where candidates come from: torrent add-ons (streams), Cinemeta (runtime), UDP trackers (live seeders).
// The add-ons are the ones installed in the Stremio app, or Torrentio when FastPick cannot tell.
type Sources struct {
	cfg       Config
	installed func() []string // manifest links of the stream add-ons installed in Stremio (nil: cannot tell)
	mu        sync.Mutex
	// installed add-ons that answered with streams but no torrent (WatchHub, ratings...): not asked again until
	// FastPick restarts
	notTorrent map[string]bool
}

func NewSources(cfg Config, installed func() []string) *Sources {
	return &Sources{cfg: cfg, installed: installed, notTorrent: map[string]bool{}}
}

// installedAddons: the installed stream add-ons worth asking, without Stremio's own local-files add-on.
func (s *Sources) installedAddons() []string {
	links := s.installed()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, link := range links {
		base := AddonBase(link)
		if base != "" && !strings.HasPrefix(base, s.cfg.StremioServer) && !s.notTorrent[base] && !slices.Contains(out, base) {
			out = append(out, base)
		}
	}
	return out
}

// Streams from every add-on, without duplicates (same torrent and file). An add-on that fails is left out; if all
// fail, the first error goes up.
func (s *Sources) Streams(typ, id string) ([]Stream, error) {
	bases := s.installedAddons()
	auto := len(bases) > 0
	if !auto {
		torrentio := s.cfg.TorrentioURL
		if s.cfg.TorrentioConfig != "" {
			torrentio += "/" + s.cfg.TorrentioConfig
		}
		bases = []string{torrentio}
	}
	lists := make([][]Stream, len(bases))
	errs := make([]error, len(bases))
	var wg sync.WaitGroup
	for i, base := range bases {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var body struct {
				Streams []Stream `json:"streams"`
			}
			errs[i] = getJSON(context.Background(), fmt.Sprintf("%s/stream/%s/%s.json", base, typ, url.QueryEscape(id)), 15*time.Second, &body)
			lists[i] = body.Streams
		}()
	}
	wg.Wait()
	var out []Stream
	seen := map[string]bool{}
	ok := false
	for i, list := range lists {
		if errs[i] != nil {
			continue
		}
		ok = true
		if auto && len(list) > 0 && !slices.ContainsFunc(list, func(st Stream) bool { return st.InfoHash() != "" }) {
			s.mu.Lock()
			s.notTorrent[bases[i]] = true
			s.mu.Unlock()
		}
		for _, st := range list {
			if st.InfoHash() == "" {
				if !auto {
					out = append(out, st) // Torrentio's streams without a torrent pass through untouched
				}
				continue
			}
			key := fmt.Sprintf("%s/%d", strings.ToLower(st.InfoHash()), st.FileIdx())
			if !seen[key] {
				seen[key] = true
				out = append(out, st)
			}
		}
	}
	if !ok {
		return nil, errs[0]
	}
	return out, nil
}

var firstNumber = regexp.MustCompile(`\d+`)

// RuntimeSec is Cinemeta's runtime, or 0 when missing or implausible (it lists The West Wing as "1 min", which made
// every episode look like it needed 44x its real speed).
func (s *Sources) RuntimeSec(typ, id string) float64 {
	var m struct {
		Meta struct {
			Runtime any `json:"runtime"`
		} `json:"meta"`
	}
	if getJSON(context.Background(), fmt.Sprintf("%s/meta/%s/%s.json", s.cfg.CinemetaURL, typ, showOf(id)), 5*time.Second, &m) != nil {
		return 0
	}
	minutes, _ := strconv.Atoi(firstNumber.FindString(fmt.Sprint(m.Meta.Runtime)))
	lo, hi := 15, 180
	if typ == "movie" {
		lo, hi = 40, 300
	}
	if minutes >= lo && minutes <= hi {
		return float64(minutes * 60)
	}
	return 0
}

// Live seeder and leecher counts from the trackers.
type Live struct{ S, L uint32 }

// LiveSeeders asks the trackers by UDP scrape (BEP 15), taking the most any tracker reports.
func (s *Sources) LiveSeeders(hashes []string) map[string]Live {
	out := map[string]Live{}
	if len(s.cfg.Trackers) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, tr := range s.cfg.Trackers {
		for i := 0; i < len(hashes); i += 70 {
			chunk := hashes[i:min(i+70, len(hashes))]
			wg.Add(1)
			go func() {
				defer wg.Done()
				got := scrapeOne(tr, chunk, ms(s.cfg.ScrapeTimeoutMs))
				mu.Lock()
				defer mu.Unlock()
				for h, v := range got {
					o := out[h]
					out[h] = Live{max(o.S, v.S), max(o.L, v.L)}
				}
			}()
		}
	}
	wg.Wait()
	return out
}

func scrapeOne(tr Tracker, hashes []string, timeout time.Duration) map[string]Live {
	conn, err := net.DialTimeout("udp4", net.JoinHostPort(tr.Host, strconv.Itoa(tr.Port)), timeout)
	if err != nil {
		return nil
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	req := make([]byte, 16)
	binary.BigEndian.PutUint64(req, 0x41727101980) // protocol id; action 0 = connect
	_, _ = rand.Read(req[12:16])
	if _, err := conn.Write(req); err != nil {
		return nil
	}
	buf := make([]byte, 16+12*len(hashes)+64)
	n, err := conn.Read(buf)
	if err != nil || n < 16 || binary.BigEndian.Uint32(buf) != 0 {
		return nil
	}
	scrape := make([]byte, 16+20*len(hashes))
	copy(scrape[0:8], buf[8:16]) // connection id
	binary.BigEndian.PutUint32(scrape[8:], 2)
	_, _ = rand.Read(scrape[12:16])
	for i, h := range hashes {
		b, _ := hex.DecodeString(h)
		copy(scrape[16+20*i:], b)
	}
	if _, err := conn.Write(scrape); err != nil {
		return nil
	}
	n, err = conn.Read(buf)
	if err != nil || n < 8 || binary.BigEndian.Uint32(buf) != 2 {
		return nil
	}
	out := map[string]Live{}
	for i, h := range hashes {
		o := 8 + 12*i
		if o+12 <= n {
			out[h] = Live{S: binary.BigEndian.Uint32(buf[o:]), L: binary.BigEndian.Uint32(buf[o+8:])}
		}
	}
	return out
}

var trailingManifest = regexp.MustCompile(`/manifest\.json$`)

// AddonBase is an add-on's base address from its manifest link (which carries the add-on's own settings), or "".
func AddonBase(link string) string {
	trimmed := strings.TrimRight(trailingManifest.ReplaceAllString(strings.TrimSpace(link), ""), "/")
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	return strings.TrimRight(u.String(), "/")
}
