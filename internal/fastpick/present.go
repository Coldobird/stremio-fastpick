package fastpick

import (
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
)

// What Stremio shows: one row per file (verdict first, then file name, then numbers).

func mb(b float64) string {
	if b >= 10485760 {
		return fmt.Sprintf("%.0f", b/1048576)
	}
	return fmt.Sprintf("%.1f", b/1048576)
}

func fmtWait(s float64) string {
	if s < 90 {
		return fmt.Sprintf("%d s", int(math.Ceil(s)))
	}
	return fmt.Sprintf("%d min", int(math.Ceil(s/60)))
}

func ago(d time.Duration) string {
	return fmt.Sprintf("%d min ago", max(1, int(math.Round(d.Minutes()))))
}

func atLeast(alone bool) string {
	if alone {
		return ""
	}
	return "≥"
}

func verdictLine(v Verdict, anyData bool, deadSeconds float64) string {
	x := ""
	if v.HasLB {
		x = fmt.Sprintf("%s%.1f× the speed it needs", atLeast(v.Alone), v.Ratio)
	}
	switch v.Kind {
	case "safe":
		return "✅ Plays smoothly · " + x
	case "border":
		return "🟡 Might pause · " + x
	case "wait":
		return fmt.Sprintf("⏳ Let it load ~%s first · %s", fmtWait(v.Wait), x)
	case "slow":
		return "🐢 Too slow · " + x
	case "testing":
		return "🔄 Testing…"
	case "nopeers":
		return "❌ Nobody is seeding"
	case "wrongfile":
		return "⚠️ Probably not this video (a sample/extra, or the file is far too small)"
	case "dead":
		if anyData {
			return fmt.Sprintf("❌ No data in %g s — dead", deadSeconds)
		}
		return "❓ No data from any source — check Stremio / internet"
	}
	return "· Not tested"
}

func numbersLine(c *Candidate, st *Tester, v Verdict) string {
	var parts []string
	if v.HasLB {
		how := "shared test"
		if v.Alone {
			how = "alone"
		}
		if st != nil && st.Cached != nil && st.Solo == nil {
			how += ", " + ago(time.Since(st.Cached.At))
		}
		parts = append(parts, fmt.Sprintf("⬇ %s%s MB/s (%s) · needs %s", atLeast(v.Alone), mb(v.LB), how, mb(c.Required)))
	} else {
		parts = append(parts, fmt.Sprintf("needs %s MB/s", mb(c.Required)))
	}
	if c.SizeText != "" {
		parts = append(parts, "💾 "+c.SizeText)
	}
	switch {
	case c.Live != nil:
		parts = append(parts, fmt.Sprintf("👤 %d", c.Live.S))
	case c.Seeders != nil:
		parts = append(parts, fmt.Sprintf("👤 %d", *c.Seeders))
	default:
		parts = append(parts, "👤 ?")
	}
	return strings.Join(parts, " · ")
}

// audioLabel: the chosen audio language: 🗣️PT = the file has it (checked), 🗣️PT? = the title says so, 🔇PT = checked,
// it doesn't.
func audioLabel(a *AudioCheck, c *Candidate) string {
	switch a.Status(c) {
	case "yes":
		return " 🗣️" + a.Short()
	case "likely":
		return " 🗣️" + a.Short() + "?"
	case "no":
		return " 🔇" + a.Short()
	}
	return ""
}

// PresentStreams is the list Stremio shows for a test (the caller holds the lock).
func PresentStreams(t *SpeedTest) []Stream {
	if t.Err != "" {
		return []Stream{{"name": "ℹ️ Info\n❌ no sources", "title": "FastPick couldn't reach your torrent add-ons\nTap to try again",
			"externalUrl": reopenURL(t), "behaviorHints": infoHints}}
	}
	if len(t.cands) == 0 {
		if t.tio == nil {
			return []Stream{}
		}
		return t.tio
	}
	if !t.serverUp {
		out := make([]Stream, len(t.tio))
		for i, s := range t.tio {
			row := maps.Clone(s)
			row["name"] = "FastPick\nnot tested"
			row["title"] = "⚠️ Stremio's streaming server is not running — not tested\n" + s.Text()
			delete(row, "description")
			out[i] = row
		}
		return out
	}
	anyData := false
	for _, st := range t.testers {
		anyData = anyData || st.Par != nil && st.Par.HasData() || st.Solo != nil && st.Solo.HasData() || st.Cached != nil
	}
	items := t.Items()
	// "Show only those": files checked and found without the language go too (unless nothing would be left).
	if t.audio.Mode() == "only" && t.audio.Lang() != "" {
		var kept []Item
		for _, it := range items {
			if t.audio.Status(it.C) != "no" {
				kept = append(kept, it)
			}
		}
		if len(kept) > 0 {
			items = kept
		}
	}
	var rows []Stream
	if t.Running {
		rows = append(rows, statusRow(t))
	}
	for i, it := range items {
		row := maps.Clone(it.C.Raw)
		// The ⭐ marks a source that may play: never a dead one, one nobody seeds, or a sample/extra.
		star := ""
		if i == 0 && !slices.Contains([]string{"dead", "nopeers", "wrongfile"}, it.V.Kind) {
			star = " ⭐"
		}
		res := "?"
		if it.C.Res != 0 {
			res = fmt.Sprintf("%dp", it.C.Res)
		}
		safe := ""
		if it.V.Kind == "safe" {
			safe = " ✅"
		}
		row["name"] = fmt.Sprintf("FastPick%s\n%s%s%s", star, res, safe, audioLabel(t.audio, it.C))
		row["title"] = fmt.Sprintf("%s\n%s\n%s", verdictLine(it.V, anyData, t.cfg.DeadSeconds), it.C.FirstLine, numbersLine(it.C, it.St, it.V))
		delete(row, "description") // (other add-ons' text field; Stremio would show it instead of the title)
		rows = append(rows, row)
	}
	return rows
}

var infoHints = map[string]any{"notWebReady": true}

// refreshOffRow is shown first when the list can no longer update itself in the app (see StremioUI.OffReason).
func refreshOffRow(t *SpeedTest) Stream {
	return Stream{"name": "ℹ️ Info\n⚠️ no auto-update", "title": "Restart Stremio to turn it back on", "externalUrl": reopenURL(t), "behaviorHints": infoHints}
}

func reopenURL(t *SpeedTest) string {
	return fmt.Sprintf("stremio:///detail/%s/%s/%s", t.Type, showOf(t.ID), url.QueryEscape(t.ID))
}

// statusRow is shown first while the test still runs: how long until the best is confirmed. Labelled "ℹ️ Info" so it
// does not look like a source. Tapping it reopens the title.
func statusRow(t *SpeedTest) Stream {
	name, title := fmt.Sprintf("ℹ️ Info\n🔄 ~%d s", max(5, int(math.Ceil(t.SecondsLeft()/5))*5)), "Still testing · this list updates by itself"
	if t.SlowSources() {
		name = "ℹ️ Info\n🐢 slow sources"
		if t.Round > 1 {
			name += fmt.Sprintf(" · round %d", t.Round)
		}
		title = "Finding a good one may take a few minutes · this list updates by itself"
	}
	return Stream{"name": name, "title": title, "externalUrl": reopenURL(t), "behaviorHints": infoHints}
}
