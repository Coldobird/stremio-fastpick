package fastpick

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Stream is one row of an add-on's stream list, kept as it came (Stremio may use fields FastPick does not know).
type Stream map[string]any

func (s Stream) str(key string) (string, bool) {
	v, ok := s[key].(string)
	return v, ok
}

func (s Stream) hints() map[string]any {
	h, _ := s["behaviorHints"].(map[string]any)
	return h
}

// Text is the stream's text: Torrentio's "title", or "description" in other add-ons.
func (s Stream) Text() string {
	if t, ok := s.str("title"); ok {
		return t
	}
	d, _ := s.str("description")
	return d
}

func (s Stream) InfoHash() string { h, _ := s.str("infoHash"); return h }

func (s Stream) FileIdx() int {
	if v, ok := s["fileIdx"].(float64); ok {
		return int(v)
	}
	return 0
}

// Candidate is a torrent file from an add-on's list, with what FastPick works out about it.
type Candidate struct {
	Raw       Stream
	Text      string
	Hash      string
	Idx       int
	FirstLine string
	Res       int
	Codec     string
	Source    string
	Seeders   *int   // the add-on's count: 0 = nobody seeding, nil = not given
	SizeText  string // "" = unknown
	Size      float64
	Extra     bool

	Required  float64 // bytes per second playback needs
	BaseQ     float64
	WrongFile bool
	Live      *Live // live seeder count from the trackers
	bonus     func(*Candidate) float64
}

// Q is the quality score, plus the audio-language bonus (it can change while the test runs, as probes come back).
func (c *Candidate) Q() float64 {
	if c.bonus == nil {
		return c.BaseQ
	}
	return c.BaseQ + c.bonus(c)
}

func (c *Candidate) fileKey() string { return fmt.Sprintf("%s/%d", c.Hash, c.Idx) }

var (
	reSize    = regexp.MustCompile(`([\d.]+)\s*([GM])B`)
	reRes     = regexp.MustCompile(`(?i)\b(2160|1440|1080|720|576|480|360)p\b`)
	re4k      = regexp.MustCompile(`(?i)\b4k\b`)
	reAV1     = regexp.MustCompile(`(?i)\b(av1)\b`)
	reHEVC    = regexp.MustCompile(`(?i)\b(x265|h\.?265|hevc)\b`)
	reBluray  = regexp.MustCompile(`(?i)\b(blu-?ray|bdrip|brrip)\b`)
	reWebDL   = regexp.MustCompile(`(?i)\bweb-?dl\b`)
	reWebRip  = regexp.MustCompile(`(?i)\bweb-?rip\b`)
	reWeb     = regexp.MustCompile(`(?i)\bweb\b`)
	reHDTV    = regexp.MustCompile(`(?i)\bhdtv\b`)
	reSizeTag = regexp.MustCompile(`💾\s*([\d.]+\s*[GM]B)`)
	reSeeders = regexp.MustCompile(`👤\s*(\d+)`)
	reExtra   = regexp.MustCompile(`(?i)\b(sample|featurettes?|extras?|trailer|behind[ ._-]the[ ._-]scenes|histories)\b`)
)

func parseSize(s string) float64 {
	m := reSize.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseFloat(m[1], 64)
	if m[2] == "G" {
		return n * 1073741824
	}
	return n * 1048576
}

// ParseCandidate reads Torrentio's layout (name, then title lines with 👤 seeders and 💾 size); other torrent
// add-ons put the text in "description" and the size in behaviorHints.videoSize.
func ParseCandidate(s Stream) *Candidate {
	lines := strings.Split(s.Text(), "\n")
	meta := ""
	for _, l := range lines {
		if strings.Contains(l, "👤") {
			meta = l
			break
		}
	}
	hints := s.hints()
	filename, _ := hints["filename"].(string)
	name, _ := s.str("name")
	text := fmt.Sprintf("%s %s %s", name, strings.Join(lines[:min(2, len(lines))], " "), filename)
	c := &Candidate{Raw: s, Text: strings.Join(lines, "\n"), Hash: strings.ToLower(s.InfoHash()), Idx: s.FileIdx(), FirstLine: lines[0]}
	if m := reRes.FindStringSubmatch(text); m != nil {
		c.Res, _ = strconv.Atoi(m[1])
	} else if re4k.MatchString(text) {
		c.Res = 2160
	}
	switch {
	case reAV1.MatchString(text):
		c.Codec = "av1"
	case reHEVC.MatchString(text):
		c.Codec = "hevc"
	default:
		c.Codec = "h264"
	}
	switch {
	case reBluray.MatchString(text):
		c.Source = "bluray"
	case reWebDL.MatchString(text):
		c.Source = "webdl"
	case reWebRip.MatchString(text):
		c.Source = "webrip"
	case reWeb.MatchString(text):
		c.Source = "webdl"
	case reHDTV.MatchString(text):
		c.Source = "hdtv"
	default:
		c.Source = "other"
	}
	videoSize, _ := hints["videoSize"].(float64)
	if m := reSizeTag.FindStringSubmatch(meta); m != nil {
		c.SizeText = m[1]
	} else if videoSize > 0 {
		c.SizeText = fmt.Sprintf("%.1f GB", videoSize/1073741824)
	}
	if m := reSeeders.FindStringSubmatch(meta); m != nil {
		n, _ := strconv.Atoi(m[1])
		c.Seeders = &n
	}
	c.Size = videoSize
	if c.Size == 0 {
		c.Size = parseSize(c.SizeText)
	}
	fileName := filename
	if fileName == "" && len(lines) > 2 {
		fileName = lines[1]
	}
	c.Extra = reExtra.MatchString(fileName)
	return c
}

// Lowest bitrate a real video at this resolution has (below it, the add-on matched a sample/extra from a pack).
var minPlausibleMbps = map[int]float64{2160: 1.5, 1440: 1, 1080: 0.5, 720: 0.3}

func LooksLikeWrongFile(c *Candidate, runtimeSec float64) bool {
	if c.Extra {
		return true
	}
	if c.Size == 0 {
		return false
	}
	least, ok := minPlausibleMbps[c.Res]
	if !ok {
		least = 0.15
	}
	return c.Size*8/runtimeSec/1e6 < least
}

// How much picture a codec gets out of each bit, relative to H.264.
var codecEfficiency = map[string]float64{"av1": 2.0, "hevc": 1.6, "h264": 1.0}
var sourceScore = map[string]float64{"bluray": 1, "webdl": 0.9, "webrip": 0.75, "hdtv": 0.5, "other": 0.4}

// QualityScore: "fill" = how close the file's codec-adjusted bitrate is to the point where more bitrate stops being
// visible at its resolution (visibleMbpsAt1080 of H.264 at 1080p, scaled by pixel count). A starved file looks like a
// lower resolution, so the visible resolution is res * sqrt(fill): a 1080p AV1 file at 0.9 Mbps ranks below a
// full-bitrate 720p file, and among 1080p files the better-fed one wins. Resolution is capped at the screen.
func QualityScore(c *Candidate, cfg Config) float64 {
	res := float64(c.Res)
	if res == 0 {
		res = 480
	}
	screen := float64(cfg.MaxHeight)
	if screen == 0 {
		screen = 2160
	}
	res = math.Min(res, screen)
	transparentMbps := cfg.VisibleMbpsAt1080 * res * res / (1080 * 1080)
	fill := 0.6
	if c.Required > 0 {
		fill = math.Min(1, c.Required*8/1e6*codecEfficiency[c.Codec]/transparentMbps)
	}
	return res*math.Sqrt(fill)*10 + fill*8 + sourceScore[c.Source]*2
}
