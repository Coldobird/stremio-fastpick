package fastpick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"
)

// StremioServer is a client for Stremio's local streaming server (stremio-runtime, normally http://127.0.0.1:11470).
type StremioServer struct {
	base string
	// mayStopProbes: false while you watch something (Stremio probes the file you play too).
	mayStopProbes func() bool
	mu            sync.Mutex
	removed       map[string]bool          // hashes already removed (and not re-opened since)
	probing       map[string]chan struct{} // hash -> closed when its audio probe ends
}

func NewStremioServer(base string, mayStopProbes func() bool) *StremioServer {
	return &StremioServer{base: base, mayStopProbes: mayStopProbes, removed: map[string]bool{}, probing: map[string]chan struct{}{}}
}

// client names itself: Torrentio refuses Go's default User-Agent ("Go-http-client", 403).
var client = &http.Client{Transport: namedTransport{}}

type namedTransport struct{}

var transport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = dialWithPublicDNS
	return t
}()

func (namedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", "FastPick")
	return transport.RoundTrip(r)
}

// publicDNS: some home networks' DNS cannot find an add-on's address (seen in Brazil for torrentio.strem.fun) while
// the Stremio app still reaches it through its browser's own secure DNS. FastPick then asks public DNS servers.
var publicDNS = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, network, "1.1.1.1:53")
	if err != nil {
		c, err = d.DialContext(ctx, network, "8.8.8.8:53")
	}
	return c, err
}}

func dialWithPublicDNS(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, network, addr)
	var dnsErr *net.DNSError
	if !errors.As(err, &dnsErr) {
		return conn, err
	}
	host, port, _ := net.SplitHostPort(addr)
	ips, lookupErr := publicDNS.LookupHost(ctx, host)
	if lookupErr != nil {
		return nil, err
	}
	for _, ip := range ips {
		if conn, dialErr := d.DialContext(ctx, network, net.JoinHostPort(ip, port)); dialErr == nil {
			return conn, nil
		}
	}
	return nil, err
}

func getJSON(ctx context.Context, u string, timeout time.Duration, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	r, err := client.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode >= 400 {
		return fmt.Errorf("%s answered %d", req.URL.Host, r.StatusCode)
	}
	return json.NewDecoder(r.Body).Decode(out)
}

// IsUp: under heavy load the server can take a few seconds to answer, so one slow reply is not "down".
func (s *StremioServer) IsUp() bool {
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/settings", nil)
		r, err := client.Do(req)
		if err == nil {
			r.Body.Close()
		}
		cancel()
		if err == nil && r.StatusCode < 400 {
			return true
		}
	}
	return false
}

// OpenReader reads the file over HTTP, which makes the engine fetch pieces from the start, exactly like playback
// does. Calling the returned func stops reading (the engine itself keeps downloading until removed).
func (s *StremioServer) OpenReader(hash string, idx int) (stop func()) {
	s.mu.Lock()
	delete(s.removed, hash)
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/%s/%d", s.base, hash, idx), nil)
		if r, err := client.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, r.Body)
			r.Body.Close()
		}
	}()
	return cancel
}

// TorrentStats is what the server reports for one torrent.
type TorrentStats struct {
	DownloadSpeed float64 `json:"downloadSpeed"`
	Downloaded    float64 `json:"downloaded"`
}

// Stats for one torrent, or nil (no answer, or no such engine).
func (s *StremioServer) Stats(hash string, idx int) *TorrentStats {
	var st *TorrentStats
	if getJSON(context.Background(), fmt.Sprintf("%s/%s/%d/stats.json", s.base, hash, idx), 900*time.Millisecond, &st) != nil {
		return nil
	}
	return st
}

// AllStats for every engine, or nil.
func (s *StremioServer) AllStats() map[string]*TorrentStats {
	var st map[string]*TorrentStats
	if getJSON(context.Background(), s.base+"/stats.json", 3*time.Second, &st) != nil {
		return nil
	}
	return st
}

// ProbeAudio returns the audio tracks of a torrent that is downloading, via Stremio's ffprobe (ok=false: unknown).
// A probe reads the file through the server, which would re-create a removed engine, so it only starts while the
// engine is open, and a remove asked for meanwhile waits until it ends.
func (s *StremioServer) ProbeAudio(hash string, idx int) (tracks []AudioTrack, ok bool) {
	s.mu.Lock()
	if s.removed[hash] {
		s.mu.Unlock()
		return nil, false
	}
	done := make(chan struct{})
	s.probing[hash] = done
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.probing[hash] == done {
			delete(s.probing, hash)
		}
		s.mu.Unlock()
		close(done)
	}()
	media := fmt.Sprintf("%s/%s/%d", s.base, hash, idx)
	var res struct {
		Streams []struct {
			Track string `json:"track"`
			AudioTrack
		} `json:"streams"`
	}
	err := getJSON(context.Background(), s.base+"/hlsv2/probe?mediaURL="+url.QueryEscape(media), 20*time.Second, &res)
	if err != nil || res.Streams == nil {
		if err != nil {
			s.stopProbe(hash)
		}
		return nil, false
	}
	tracks = []AudioTrack{}
	for _, st := range res.Streams {
		if st.Track == "audio" {
			tracks = append(tracks, st.AudioTrack)
		}
	}
	return tracks, true
}

var hashPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// stopProbe: the server's ffprobe has its own 2-minute limit and ignores the request going away; while it runs it
// keeps reading, so a slow torrent kept downloading long after FastPick gave up on it. Stops that ffprobe (found by
// the torrent's hash in its command line).
func (s *StremioServer) stopProbe(hash string) {
	if hashPattern.MatchString(hash) && s.mayStopProbes() {
		stopFFprobe(hash)
	}
}

// Remove: removing the same engine twice crashes Stremio's server (its storage closes a file handle that is already
// null: "The fd argument must be of type number. Received null"), so each engine is removed only once.
func (s *StremioServer) Remove(hash string) {
	s.mu.Lock()
	if s.removed[hash] {
		s.mu.Unlock()
		return
	}
	s.removed[hash] = true
	probe := s.probing[hash]
	s.mu.Unlock()
	go func() {
		if probe != nil {
			<-probe
		}
		// (re-opened while waiting for a probe: the remove is dropped, so a later one still happens exactly once)
		s.mu.Lock()
		still := s.removed[hash]
		s.mu.Unlock()
		if still {
			var ignored any
			_ = getJSON(context.Background(), fmt.Sprintf("%s/%s/remove", s.base, hash), 10*time.Second, &ignored)
		}
	}()
}

// WarmPool keeps reading the top pick for a while after testing, so peers stay connected and a buffer exists when
// you click. Guarded by the app's lock.
type WarmPool struct {
	mu      *sync.Mutex
	stremio *StremioServer
	readers map[string]*warmReader
}

type warmReader struct {
	stop  func()
	timer *time.Timer
}

func NewWarmPool(mu *sync.Mutex, stremio *StremioServer) *WarmPool {
	return &WarmPool{mu: mu, stremio: stremio, readers: map[string]*warmReader{}}
}

func (w *WarmPool) Has(hash string) bool { return w.readers[hash] != nil }

// Add keeps c downloading for d, with its open reader (or a new one).
func (w *WarmPool) Add(c *Candidate, d time.Duration, reader func()) {
	if w.readers[c.Hash] != nil {
		if reader != nil {
			reader() // already kept downloading by its own reader
		}
		return
	}
	if reader == nil {
		reader = w.stremio.OpenReader(c.Hash, c.Idx)
	}
	r := &warmReader{stop: reader}
	r.timer = time.AfterFunc(d, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.readers[c.Hash] == r {
			w.Drop(c.Hash)
		}
	})
	w.readers[c.Hash] = r
}

func (w *WarmPool) Drop(hash string) {
	if r := w.readers[hash]; r != nil {
		r.timer.Stop()
		r.stop()
		delete(w.readers, hash)
	}
}

func (w *WarmPool) DropAll() {
	for hash := range w.readers {
		w.Drop(hash)
	}
}
