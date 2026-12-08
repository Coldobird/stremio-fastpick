package fastpick

import "testing"

// qualityProbe scores a file the way the list ranks it, on a 1080p screen.
type qualityProbe struct{ cfg Config }

func newQualityProbe() qualityProbe {
	return qualityProbe{Config{MaxHeight: 1080, VisibleMbpsAt1080: 8}}
}

// Score of a file with this resolution, codec and bitrate (Mbps).
func (q qualityProbe) Score(res int, codec string, mbps float64) float64 {
	return QualityScore(&Candidate{Res: res, Codec: codec, Source: "webdl", Required: mbps * 1e6 / 8}, q.cfg)
}

func TestQualityABitrateStarved1080pFileRanksBelowAWellFed720pFile(t *testing.T) {
	q := newQualityProbe()
	if !(q.Score(1080, "av1", 0.9) < q.Score(720, "h264", 4)) {
		t.Fatal("a starved 1080p file should rank below a well-fed 720p file")
	}
}

func TestQualityAmong1080pFilesTheBetterFedOneWinsAndCodecEfficiencyCounts(t *testing.T) {
	q := newQualityProbe()
	if !(q.Score(1080, "h264", 8) > q.Score(1080, "h264", 3)) {
		t.Fatal("the better-fed file should win")
	}
	if !(q.Score(1080, "hevc", 3) > q.Score(1080, "h264", 3)) {
		t.Fatal("a more efficient codec should count")
	}
}

func TestQualityResolutionAboveTheScreenGivesNoExtraCredit(t *testing.T) {
	q := newQualityProbe()
	if a, b := q.Score(2160, "h264", 40), q.Score(1080, "h264", 40); a != b {
		t.Fatalf("2160p scored %v, 1080p %v", a, b)
	}
}

func TestSpeedEstimateAveragesTheLast3SecondsButUsesTheLowestWhenSpeedIsFalling(t *testing.T) {
	cases := []struct {
		speeds []float64
		want   float64
		ok     bool
	}{
		{[]float64{1, 2, 3, 3, 3}, 3, true},
		{[]float64{10, 9, 4, 3, 2}, 2, true},
		{[]float64{5, 5}, 0, false}, // too few readings
	}
	for _, c := range cases {
		got, ok := LowerBound(c.speeds, 3)
		if got != c.want || ok != c.ok {
			t.Errorf("LowerBound(%v) = %v, %v; want %v, %v", c.speeds, got, ok, c.want, c.ok)
		}
	}
}
