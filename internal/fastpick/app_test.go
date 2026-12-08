package fastpick

// Behaviour tests (ports of test/fastpick.test.mjs): FastPick runs for real against HTTP fakes of Stremio's server
// and the torrent add-ons, with fast timings.

import (
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"testing"
	"time"
)

func sleep(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

func msec(n int) time.Duration { return time.Duration(n) * time.Millisecond }

func isRefresh(why string) func(Entry) bool {
	return func(e Entry) bool { return e["type"] == "refresh" && (why == "" || e["why"] == why) }
}

func TestPicksTheBestQualityThatIsFastEnoughAloneEvenIfItLookedSlowWhileSharingTheLine(t *testing.T) {
	h := NewHarness(t, HarnessOptions{LineCap: 3 * MB})
	h.Title("tt1:1:1", []File{
		{Name: "Show S01E01 1080p WEB-DL H264-BIG", SizeGB: 2.6, Cap: 3 * MB}, // needs ~1 MB/s; on a 3 MB/s line: shared ~1, alone 3
		{Name: "Show S01E01 1080p x265-SMALL", SizeGB: 0.7, Cap: 1.2 * MB},
		{Name: "Show S01E01 720p x264-OLD", SizeGB: 0.5, Cap: 1 * MB, Res: "720p"},
	})
	h.Start()
	list := h.Open("tt1:1:1")
	h.Expect.Match(`BIG`, list.Pick().Title())
	h.Expect.Match(`^✅ Plays smoothly · [\d.]+× the speed it needs$`, list.Verdict("Show S01E01 1080p WEB-DL H264-BIG"))
	h.Expect.Match(`\(alone\)`, list.Pick().Line(2))
}

func TestDoesNotPickAFileThatCannotReachTwiceTheSpeedItNeedsAlone(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt2:1:1", []File{
		{Name: "Show 1080p WEB-DL H264-WEAK", SizeGB: 2.6, Cap: 1.3 * MB},
		{Name: "Show 1080p x265-FIT", SizeGB: 0.7, Cap: 2 * MB},
	})
	h.Start()
	list := h.Open("tt2:1:1")
	h.Expect.Match(`FIT`, list.Pick().Title())
	h.Expect.Match(`^🟡 Might pause`, list.Verdict("Show 1080p WEB-DL H264-WEAK"))
}

func TestMarksASwarmThatSendsNothingAsDeadAndListsItLast(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt3:1:1", []File{
		{Name: "Show 1080p WEB-DL H264-DEAD", SizeGB: 2.6, Cap: 0},
		{Name: "Show 1080p x265-OK", SizeGB: 0.7, Cap: 2 * MB},
	})
	h.Start()
	h.Open("tt3:1:1")
	h.Finished("tt3:1:1")
	list := h.Open("tt3:1:1")
	h.Expect.Match(`OK`, list.Pick().Title())
	h.Expect.Match(`^❌ No data`, list.Verdict("Show 1080p WEB-DL H264-DEAD"))
	h.Expect.Equal("Show 1080p WEB-DL H264-DEAD", list.Files[len(list.Files)-1].Line(1))
}

func TestWhileStillCheckingAFirstRowSaysHowLongIsLeftOnceDoneItIsGone(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt8:1:1", []File{
		{Name: "Show 1080p WEB-DL H264-A", SizeGB: 2.6, Cap: 0.2 * MB}, // too slow: testing goes on past the answer
		{Name: "Show 1080p x265-B", SizeGB: 0.7, Cap: 0.1 * MB},
	})
	h.Start(func(c *Config) { c.FirstAnswerMs = 150 })
	during := h.Open("tt8:1:1")
	h.Expect.True(!during.Rows[0].Has("infoHash"))
	h.Expect.Match(`^ℹ️ Info\n🔄 ~\d+ s$`, during.Rows[0].Name())
	h.Expect.Equal("Still testing · this list updates by itself", during.Rows[0].Title())
	h.Expect.Match(`^stremio:///detail/series/tt8/tt8%3A1%3A1$`, during.Rows[0].str("externalUrl"))
	h.Finished("tt8:1:1")
	after := h.Open("tt8:1:1")
	for _, r := range after.Rows {
		h.Expect.True(r.Has("infoHash"))
	}
}

func TestWhenTheStremioAppCanBeRefreshedTheListComesAtOnceAndIsRefreshedWithTheFinalOrder(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	h.Title("tt10:1:1", []File{
		{Name: "Show 1080p WEB-DL H264-BEST", SizeGB: 2.6, Cap: 3 * MB},
		{Name: "Show 720p x264-LIGHT", SizeGB: 0.4, Cap: 1 * MB, Res: "720p"},
	})
	h.Start() // firstAnswerMs 8000: without the refresh the answer would wait for the result
	shown := h.Open("tt10:1:1")
	h.Expect.True(shown.Ms < 500, "answered after ", shown.Ms, " ms")
	h.Expect.Match(`🔄`, shown.Rows[0].Name())
	h.Expect.Equal([]string{"Show 1080p WEB-DL H264-BEST", "Show 720p x264-LIGHT"}, shown.FileNames(), "in quality order")
	h.Finished("tt10:1:1")
	h.WaitForLog("a refresh", isRefresh(""))
	refreshed := h.App.Refreshed()
	h.Expect.Equal(1, len(refreshed))
	now := refreshed[0]
	for _, r := range now.Rows {
		h.Expect.True(r.Has("infoHash"), `no "checking" row any more`)
	}
	h.Expect.Match(`^✅[^\n]*\n[^\n]*BEST`, now.Pick().Title())
}

func TestARefreshNeverTouchesATitleYouHaveLeft(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	h.Title("tt11:1:1", []File{{Name: "Show 1080p WEB-DL H264-A", SizeGB: 2.6, Cap: 3 * MB, Delay: msec(400)}})
	h.Title("tt12:1:1", []File{{Name: "Show 1080p WEB-DL H264-B", SizeGB: 2.6, Cap: 3 * MB}})
	h.Start()
	h.Open("tt11:1:1")
	h.App.Show("tt12:1:1") // looking at another title's page, without FastPick being asked yet
	h.Finished("tt11:1:1")
	h.WaitForLog("a refresh", isRefresh(""))
	h.Expect.Equal(0, len(h.App.Refreshed()))
	for _, e := range h.Logs() {
		if isRefresh("")(e) {
			h.Expect.Equal("showing another title", e["result"])
			break
		}
	}
}

func TestAudioPutThemFirstADubbedSourceIsThePickOverABetterOneWithoutThatLanguage(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt13:1:1", []File{
		{Name: "Show 1080p WEB-DL H264-BIG", SizeGB: 2.6, Cap: 3 * MB},
		{Name: "Show 720p Dublado-DUB", SizeGB: 0.5, Cap: 2 * MB, Res: "720p", Flags: "🇬🇧 / 🇵🇹", Audio: []string{"eng", "por"}},
	})
	h.Start()
	h.Configure(map[string]string{"audioLang": "pt", "audioMode": "prefer"})
	h.Open("tt13:1:1")
	h.Finished("tt13:1:1")
	sleep(200) // the pick's probe
	list := h.Open("tt13:1:1")
	h.Expect.Match(`DUB`, list.Pick().Title())
	h.Expect.Match(`🗣️PT$`, list.Pick().Name(), "checked: the file has Portuguese audio")
	h.Expect.Equal(2, len(list.Files))
}

func TestAudioASourceWhoseTitleSaysDubladoButWhoseFileHasNoPortugueseTrackLosesThePick(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt14:1:1", []File{
		{Name: "Show 1080p Dublado WEB-DL-FAKE", SizeGB: 2.6, Cap: 3 * MB, Audio: []string{"eng"}},
		{Name: "Show 720p Dublado-REAL", SizeGB: 0.5, Cap: 2 * MB, Res: "720p", Audio: []string{"por"}},
	})
	h.Start()
	h.Configure(map[string]string{"audioLang": "pt", "audioMode": "prefer"})
	h.Open("tt14:1:1")
	h.Finished("tt14:1:1")
	list := h.Open("tt14:1:1")
	h.Expect.Match(`REAL`, list.Pick().Title())
	h.Expect.Match(`🔇PT$`, list.Row("Show 1080p Dublado WEB-DL-FAKE").Name())
	sleep(3500) // test torrents are removed 3 s after the test
	// Only the pick is left (Stremio itself drops it 2 min after the pre-load stops): the probed file is gone.
	h.Expect.Equal([]string{list.Pick().str("infoHash")}, h.Stremio.Engines(), "probes leave no other torrent downloading")
}

func TestAudioShowOnlyThoseSourcesWithoutTheLanguageAreNotListed(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt15:1:1", []File{
		{Name: "Show 1080p WEB-DL H264-BIG", SizeGB: 2.6, Cap: 3 * MB},
		{Name: "Show 720p Dublado-DUB", SizeGB: 0.5, Cap: 2 * MB, Res: "720p", Audio: []string{"por"}},
	})
	h.Start()
	h.Configure(map[string]string{"audioLang": "pt", "audioMode": "only"})
	h.Open("tt15:1:1")
	h.Finished("tt15:1:1")
	list := h.Open("tt15:1:1")
	h.Expect.Equal([]string{"Show 720p Dublado-DUB"}, list.FileNames())
}

func TestTheConfigurePageShowsTheSavedSettings(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Start()
	h.Configure(map[string]string{"audioLang": "es", "audioMode": "only"})
	html := h.ConfigurePage()
	h.Expect.Match(`<option value="es"[^>]* selected>Español</option>`, html)
	h.Expect.Match(`value="only" checked`, html)
	h.Expect.Match(`🗣️ES = has it`, html) // the example uses the chosen language
}

func TestWhileTheTitleStaysOpenASlowStartingSourceIsTestedAgainForLongerAndBecomesThePick(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	h.Title("tt17:4:10", []File{
		{Name: "Show 1080p BluRay x265-SLOWSTART", SizeGB: 1.0, Cap: 1.2 * MB, Ramp: msec(1500)}, // 2x its need only after ~1 s
		{Name: "Show 720p x264-LIGHT", SizeGB: 0.4, Cap: 1 * MB, Res: "720p"},
	})
	h.Start() // round 1 gives each file 0.4 s alone; rounds double it
	h.Open("tt17:4:10")
	session := h.Finished("tt17:4:10")
	h.Expect.Equal("best quality confirmed", session["reason"])
	h.Expect.True(h.HasLog(func(e Entry) bool { return e["type"] == "round" && intOf(e["round"]) >= 2 }), "tested again in a later round")
	h.WaitForLog("the final refresh", isRefresh("test finished"))
	refreshed := h.App.Refreshed()
	final := refreshed[len(refreshed)-1]
	h.Expect.Match(`^✅[^\n]*\nShow 1080p BluRay x265-SLOWSTART`, final.Pick().Title())
}

func TestWhenALongerRoundStartsTheListIsRefreshedWithTheResultsSoFar(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	h.Title("tt20:4:10", []File{
		{Name: "Show 1080p BluRay x265-NEVERFAST", SizeGB: 1.0, Cap: 0.5 * MB},
		{Name: "Show 720p x264-LIGHT", SizeGB: 0.4, Cap: 1 * MB, Res: "720p"},
	})
	h.Start(func(c *Config) { c.RefreshGapMs = 0 })
	h.Open("tt20:4:10")
	h.WaitForLog("a refresh for a new round", isRefresh("new round"))
	refreshed := h.App.Refreshed()
	now := refreshed[len(refreshed)-1]
	h.Expect.Match(`🐢 slow sources · round \d`, now.Rows[0].Name())
	h.Expect.Match(`^🟡 Might pause`, now.Row("Show 1080p BluRay x265-NEVERFAST").Title())
	h.App.Show("")
	h.Finished("tt20:4:10")
}

func TestWhenNoneOfTheBestFilesLooksFastEnoughInTheFirstStepTheListWarnsItMayTakeAFewMinutes(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	h.Title("tt21:4:10", []File{
		{Name: "Show 1080p BluRay x265-CRAWL", SizeGB: 1.0, Cap: 0.15 * MB},
		{Name: "Show 1080p WEB-DL x264-CRAWL2", SizeGB: 1.2, Cap: 0.15 * MB},
		{Name: "Show 720p x264-CRAWL3", SizeGB: 0.6, Cap: 0.05 * MB, Res: "720p"},
		{Name: "Show 480p x264-LIGHT", SizeGB: 0.2, Cap: 2 * MB, Res: "480p"}, // only a low quality is fast
	})
	h.Start(func(c *Config) { c.RefreshGapMs = 0 })
	first := h.Open("tt21:4:10")
	h.Expect.Match(`🔄 ~\d+ s`, first.Rows[0].Name(), "no warning before anything is known")
	slow := func() *StreamList {
		for _, l := range h.App.Refreshed() {
			if regexp.MustCompile(`🐢`).MatchString(l.Rows[0].Name()) {
				return l
			}
		}
		return nil
	}
	h.WaitFor("a refresh warning about slow sources", func() bool { return slow() != nil })
	now := slow()
	h.Expect.Match(`^ℹ️ Info\n🐢 slow sources`, now.Rows[0].Name())
	h.Expect.Equal("Finding a good one may take a few minutes · this list updates by itself", now.Rows[0].Title())
	h.App.Show("")
	h.Finished("tt21:4:10")
}

func TestTheNextEpisodeOfAShowWithSlowSourcesWarnsFromTheStart(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	files := func() []File {
		return []File{
			{Name: "Show 1080p BluRay x265-CRAWL", SizeGB: 1.0, Cap: 0.15 * MB},
			{Name: "Show 720p x264-CRAWL2", SizeGB: 0.4, Cap: 0.05 * MB, Res: "720p"},
		}
	}
	h.Title("tt22:4:10", files())
	h.Title("tt22:4:11", files())
	h.Start()
	h.Open("tt22:4:10")
	h.WaitForLog("a finished test", func(e Entry) bool { return e["type"] == "session" }) // nothing fast enough: over after round 1
	h.App.Show("")
	h.Finished("tt22:4:10")
	next := h.Open("tt22:4:11")
	h.Expect.Match(`^ℹ️ Info\n🐢 slow sources`, next.Rows[0].Name())
	h.App.Show("")
	h.Finished("tt22:4:11")
}

func TestTheLongerRoundsStopWhenYouLeaveTheTitle(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	h.Title("tt18:4:10", []File{
		{Name: "Show 1080p BluRay x265-NEVERFAST", SizeGB: 1.0, Cap: 0.5 * MB}, // 1.3x its need: never "plays smoothly"
		{Name: "Show 720p x264-LIGHT", SizeGB: 0.4, Cap: 1 * MB, Res: "720p"},
	})
	h.Start()
	h.Open("tt18:4:10")
	h.WaitForLog("a longer round", func(e Entry) bool { return e["type"] == "round" })
	h.App.Show("") // back to Stremio's home
	session := h.Finished("tt18:4:10")
	h.Expect.Equal("you left the title", session["reason"])
}

func TestWithoutTheStremioAppNoRefreshPossibleTestingEndsAfterOneRoundAsBefore(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt19:4:10", []File{
		{Name: "Show 1080p BluRay x265-NEVERFAST", SizeGB: 1.0, Cap: 0.5 * MB},
		{Name: "Show 720p x264-LIGHT", SizeGB: 0.4, Cap: 1 * MB, Res: "720p"},
	})
	h.Start()
	h.Open("tt19:4:10")
	session := h.Finished("tt19:4:10")
	h.Expect.True(!h.HasLog(func(e Entry) bool { return e["type"] == "round" }))
	reason, _ := session["reason"].(string)
	h.Expect.Match(`best quality confirmed|all worthwhile sources tested`, reason)
}

func TestAnImplausibleRuntimeFromCinemetaIsIgnoredInsteadOfMakingEveryFileLookTooSlow(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Addons.SetRuntimeMin(1)
	h.Title("tt16:4:10", []File{{Name: "Show S04E10 1080p WEB-DL", SizeGB: 1.14, Cap: 3 * MB}})
	h.Start()
	list := h.Open("tt16:4:10")
	h.Expect.Match(`needs 0\.4 ·`, list.Pick().Line(2)) // 1.14 GB over a typical 45-min episode
	h.Expect.Match(`^✅`, list.Pick().Title())
}

func TestAnswersAsSoonAsTheBestQualityIsConfirmedWellBeforeTheDeadline(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt4:1:1", []File{{Name: "Show 1080p WEB-DL H264-FAST", SizeGB: 1.3, Cap: 4 * MB}})
	h.Start()
	list := h.Open("tt4:1:1")
	h.Expect.True(list.Ms < 3000, "answered after ", list.Ms, " ms (deadline 8000)")
	h.Expect.Match(`^✅`, list.Pick().Title())
}

func TestATorrentMeasuredForOneEpisodeIsNotRetestedForAnotherSeasonPack(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	pack := h.Title("tt5:1:1", []File{{Name: "Show S01 1080p WEB-DL H264-PACK", SizeGB: 1.3, Cap: 4 * MB}})[0]
	h.Title("tt5:1:2", []File{pack})
	h.Start()
	h.Open("tt5:1:1")
	second := h.Open("tt5:1:2")
	h.Expect.True(second.Ms < 500, "answered after ", second.Ms, " ms")
	h.Expect.Match(`, \d+ min ago\)`, second.Pick().Line(2))
}

func TestStopsTestingWhenPlaybackStartsAndDoesNotRemoveTheTorrentBeingPlayed(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt6:1:1", []File{
		{Name: "Show 1080p WEB-DL H264-A", SizeGB: 2.6, Cap: 1.3 * MB},
		{Name: "Show 1080p x265-B", SizeGB: 0.7, Cap: 0.5 * MB},
	})
	h.Start(func(c *Config) { c.FirstAnswerMs = 200 })
	h.Open("tt6:1:1")
	removedBefore := len(h.Stremio.Removed())
	h.Playback.Start()
	session := h.Finished("tt6:1:1")
	sleep(3300)
	h.Expect.Equal("you started playing", session["reason"])
	h.Expect.Equal(removedBefore, len(h.Stremio.Removed()))
}

func TestATestCutShortByOpeningAnotherTitleStartsAgainWhenTheTitleIsReopened(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	// Four "might pause" files keep the first test busy for a while.
	var busy []File
	for _, x := range []string{"A", "B", "C", "D"} {
		busy = append(busy, File{Name: "Show 1080p x265-" + x, SizeGB: 0.7, Cap: 0.32 * MB})
	}
	h.Title("tt7:1:1", busy)
	h.Title("tt7:1:2", []File{{Name: "Show 1080p x265-E", SizeGB: 0.7, Cap: 2 * MB}})
	h.Start(func(c *Config) { c.FirstAnswerMs = 150 })
	h.Open("tt7:1:1")
	h.Expect.Equal(0, len(h.Logged("session", "tt7:1:1")), "still testing")
	h.Open("tt7:1:2")
	sessions := h.Logged("session", "tt7:1:1")
	h.Expect.True(len(sessions) > 0)
	h.Expect.Equal("you opened another title", sessions[len(sessions)-1]["reason"])
	h.Open("tt7:1:1")
	h.Expect.Equal(2, len(h.Logged("request", "tt7:1:1")), "tested again")
}

func TestAFileWhoseDataArrivedTooLateForAFullEstimateStillGetsAVerdictInsteadOfTesting(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt9:1:1", []File{
		{Name: "Show 1080p x265-FAST", SizeGB: 0.7, Cap: 0.4 * MB},
		{Name: "Show 720p x264-LATE", SizeGB: 0.4, Cap: 0.1 * MB, Res: "720p", Delay: msec(330)},
	})
	h.Start(func(c *Config) { c.SoloGiveUpRatio = 0 })
	h.Open("tt9:1:1")
	h.Finished("tt9:1:1")
	list := h.Open("tt9:1:1")
	h.Expect.NotMatch(`Testing`, list.Verdict("Show 720p x264-LATE"))
}

func TestSwarmsThatAreAllSlowToStartBigSeasonPacksAreStillTestedAloneInsteadOfWrittenOff(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt10:5:14", []File{
		{Name: "Show S01-S05 1080p BluRay x265-PACK", SizeGB: 1.9, Cap: 2 * MB, Delay: msec(900)},
		{Name: "Show S05 1080p WEB-DL H264-PACK2", SizeGB: 2.8, Cap: 0.6 * MB, Delay: msec(900)},
	})
	h.Start(func(c *Config) { c.ParallelSec, c.ParallelMaxSec, c.DeadSeconds = 0.3, 0.5, 1.5 })
	h.Open("tt10:5:14")
	h.Finished("tt10:5:14")
	list := h.Open("tt10:5:14")
	h.Expect.Match(`^✅[^\n]*\nShow S01-S05 1080p BluRay x265-PACK`, list.Pick().Title())
}

func TestASampleOrExtraThatTorrentioMatchedFromASeasonPackIsNeverThePick(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt11:8:3", []File{
		{Name: "Show Season 08 + Featurettes 1080p BluRay x265", File: "Histories & Lore - 03.mkv", SizeGB: 0.03, Cap: 3 * MB},
		{Name: "Show S08 1080p WEB-DL x265 SAMPLEPACK", File: "Show.S08E03.sample.mkv", SizeGB: 0.9, Cap: 3 * MB},
		{Name: "Show S08E03 1080p x265-REAL", SizeGB: 1.2, Cap: 2 * MB},
	})
	h.Start()
	list := h.Open("tt11:8:3")
	h.Expect.Match(`REAL`, list.Pick().Title())
	h.Expect.Match(`^⚠️ Probably not this video`, list.Files[len(list.Files)-1].Title())
	h.Expect.Match(`^⚠️ Probably not this video`, list.Files[len(list.Files)-2].Title())
}

func TestNeverAsksStremioToRemoveTheSameTorrentTwice(t *testing.T) { // a double remove crashes its streaming server
	h := NewHarness(t, HarnessOptions{})
	var files []File
	for i, x := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		files = append(files, File{Name: "Show 1080p x265-" + x, SizeGB: 0.7 + float64(i)/10, Cap: (0.3 + float64(i)/10) * MB})
	}
	h.Title("tt12:1:1", files)
	h.Start(func(c *Config) { c.FirstAnswerMs = 200 })
	h.Open("tt12:1:1")
	h.Finished("tt12:1:1")
	sleep(3300) // delayed clean-up after the test
	count := func(hashes []string) map[string]int {
		m := map[string]int{}
		for _, x := range hashes {
			m[x]++
		}
		return m
	}
	created := count(h.Stremio.Created())
	for hash, n := range count(h.Stremio.Removed()) {
		h.Expect.True(n <= created[hash], hash, " removed ", n, "x, created ", created[hash], "x")
	}
}

func TestATitleYouLeaveWhileItsSourcesAreStillLoadingNeverStartsDownloading(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	left := h.TitleDelayed("tt20:1:1", msec(300), []File{{Name: "Show 1080p x265-LEFT", SizeGB: 0.7, Cap: 2 * MB}})
	h.Title("tt20:1:2", []File{{Name: "Show 1080p x265-NEXT", SizeGB: 0.7, Cap: 2 * MB}})
	h.Start()
	h.OpenWithoutWaiting("tt20:1:1")
	sleep(50)
	h.Open("tt20:1:2")
	sleep(600)
	h.Expect.True(!slices.Contains(h.Stremio.Created(), left[0].Hash))
}

func TestOpeningAnotherTitleStopsTheWarmDownloadOfThePreviousPick(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	first := h.Title("tt21:1:1", []File{{Name: "Show 1080p x265-WARM", SizeGB: 0.7, Cap: 2 * MB}})
	h.Title("tt21:1:2", []File{{Name: "Show 1080p x265-NEXT", SizeGB: 0.7, Cap: 2 * MB}})
	h.Start(func(c *Config) { c.WarmSeconds = 30 })
	h.Open("tt21:1:1")
	h.Finished("tt21:1:1")
	h.Expect.Equal([]string{"Show 1080p x265-WARM"}, h.Reading(first))
	h.Open("tt21:1:2")
	h.WaitFor("the warm download to stop", func() bool { return len(h.Reading(first)) == 0 })
}

func TestAFileNeedingMoreThanTheLineHasDeliveredSoFarIsStillTestedLast(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	h.Title("tt22:1:1", []File{
		{Name: "Show 1080p BluRay x264-HUGE", SizeGB: 4, Cap: 4 * MB, Delay: msec(900)}, // silent in step 1, fast later
		{Name: "Show 720p x264-SMALL", SizeGB: 0.4, Cap: 0.5 * MB, Res: "720p"},
	})
	h.Start(func(c *Config) { c.DeadSeconds, c.SessionMaxSec = 1.5, 20 })
	h.Open("tt22:1:1")
	session := h.Finished("tt22:1:1")
	h.Expect.Equal("best quality confirmed", session["reason"])
	list := h.Open("tt22:1:1")
	h.Expect.Match(`HUGE`, list.Pick().Title())
}

func TestARefreshTheAppDidNotAnswerIsTriedAgain(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	h.Title("tt23:1:1", []File{{Name: "Show 1080p x265-A", SizeGB: 0.7, Cap: 2 * MB}})
	h.Start()
	h.App.FailNext(1)
	h.Open("tt23:1:1")
	h.WaitFor("the refresh to be retried", func() bool { return len(h.App.Refreshed()) > 0 })
}

func TestWhenTheOpenStremioAppCanNoLongerBeRefreshedTheListSaysSoFirst(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt24:1:1", []File{{Name: "Show 1080p x265-A", SizeGB: 0.7, Cap: 2 * MB}})
	h.Start()
	h.App.SetOffReason("Restart Stremio to turn it back on")
	list := h.Open("tt24:1:1")
	h.Expect.Match(`no auto-update`, list.Rows[0].Name())
	h.Expect.Match(`Restart Stremio`, list.Rows[0].Title())
	h.Expect.Match(`x265-A`, list.Pick().Title())
}

func TestAWebPageCannotReadWhatYouWatchOrChangeTheSettingsStremioStillReadsTheLists(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt27:1:1", []File{{Name: "Show 1080p x265-A", SizeGB: 0.7, Cap: 2 * MB}})
	h.Start()
	h.Configure(map[string]string{"audioLang": "pt", "audioMode": "mark"})
	page := h.WebPage()
	logRead, err := page.ReadLog()
	if err != nil {
		t.Fatal(err)
	}
	logRead.Body.Close()
	h.Expect.Equal("", logRead.Header.Get("Access-Control-Allow-Origin"))
	saved, err := page.SaveSettings(map[string]string{"audioLang": "en", "audioMode": "only"})
	if err != nil {
		t.Fatal(err)
	}
	saved.Body.Close()
	h.Expect.Equal(http.StatusForbidden, saved.StatusCode)
	h.Expect.Match(`<option value="pt"[^>]* selected>`, h.ConfigurePage())
	status, err := page.ViaOwnDomain("/log")
	if err != nil {
		t.Fatal(err)
	}
	h.Expect.Equal(http.StatusForbidden, status)
	// a page cannot make FastPick download torrents; Stremio's page (web.stremio.com) can
	other, err := page.ListAs(page.Origin, "tt27:1:1")
	if err != nil {
		t.Fatal(err)
	}
	other.Body.Close()
	h.Expect.Equal(http.StatusForbidden, other.StatusCode)
	list, err := page.ListAs("https://web.stremio.com", "tt27:1:1")
	if err != nil {
		t.Fatal(err)
	}
	defer list.Body.Close()
	h.Expect.Equal("*", list.Header.Get("Access-Control-Allow-Origin"))
	body, _ := io.ReadAll(list.Body)
	rows := decodeStreams(t, body)
	h.Expect.Equal(1, len(rows))
	h.Expect.Equal(1, len(h.Stremio.Created()), "only the request from Stremio started a download")
}

func TestABetterFileThatWasNotInTheFirstStepIsTestedBeforeALighterOneIsConfirmed(t *testing.T) {
	// A 0.6 MB/s line: sharing it in step 1, LIGHT only "might pause"; alone it plays, and so does MID (better codec).
	h := NewHarness(t, HarnessOptions{LineCap: 0.6 * MB})
	h.Title("tt28:1:1", []File{
		{Name: "Show 1080p BluRay x264-TOP", SizeGB: 2.6, Cap: 0.2 * MB},   // in step 1, too slow
		{Name: "Show 1080p BluRay x265-MID", SizeGB: 0.6, Cap: 3 * MB},     // not in step 1
		{Name: "Show 1080p WEB-DL x264-LIGHT", SizeGB: 0.5, Cap: 0.5 * MB}, // in step 1 (the lightest)
	})
	h.Start(func(c *Config) { c.ProbeBest, c.ProbeLight = 1, 1 })
	h.Open("tt28:1:1")
	h.Finished("tt28:1:1")
	list := h.Open("tt28:1:1")
	h.Expect.Match(`MID`, list.Pick().Title())
}

func TestAudioShowOnlyThoseASourceWhoseTitleSaysDubladoButWhoseFileHasNoPortugueseIsHiddenOnceChecked(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt29:1:1", []File{
		{Name: "Show 1080p WEB-DL Dublado-FAKE", SizeGB: 2.6, Cap: 3 * MB, Audio: []string{"eng"}},
		{Name: "Show 720p Dublado-REAL", SizeGB: 0.5, Cap: 2 * MB, Res: "720p", Audio: []string{"por"}},
	})
	h.Start()
	h.Configure(map[string]string{"audioLang": "pt", "audioMode": "only"})
	h.Open("tt29:1:1")
	h.Finished("tt29:1:1")
	list := h.Open("tt29:1:1")
	h.Expect.Equal([]string{"Show 720p Dublado-REAL"}, list.FileNames())
}

func TestNoStarWhenTheTopSourceIsDead(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Title("tt30:1:1", []File{{Name: "Show 1080p x265-DEAD", SizeGB: 0.7, Cap: 0}, {Name: "Show 720p x264-DEAD2", SizeGB: 0.4, Cap: 0, Res: "720p"}})
	h.Start()
	h.Open("tt30:1:1")
	h.Finished("tt30:1:1")
	list := h.Open("tt30:1:1")
	for _, r := range list.Files {
		h.Expect.NotMatch(`⭐`, r.Name())
	}
}

func TestReadsEveryTorrentAddonInstalledInStremioInEitherCommonFormatWithoutDuplicates(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	other := NewFakeAddons()
	t.Cleanup(other.Stop)
	shared := h.Title("tt31:1:1", []File{{Name: "Show 720p x264-TIO", SizeGB: 0.4, Cap: 1 * MB, Res: "720p"}})[0]
	h.Stremio.AddSwarm(hashOf(999), SwarmOptions{Cap: 3 * MB})
	other.SetStreams("tt31:1:1", []File{shared, {Name: "Show 1080p x265-OTHER", SizeGB: 0.7, Hash: hashOf(999), Plain: true}}, 0)
	h.App.Install(h.Addons.URL()+"/manifest.json", other.URL()+"/manifest.json")
	h.Start()
	h.Open("tt31:1:1")
	h.Finished("tt31:1:1")
	list := h.Open("tt31:1:1")
	names := list.FileNames()
	sort.Strings(names)
	h.Expect.Equal([]string{"Show 1080p x265-OTHER", "Show 720p x264-TIO"}, names)
	h.Expect.Match(`^✅[^\n]*\nShow 1080p x265-OTHER\n[^\n]*💾`, list.Pick().Title())
}

func TestUsesOnlyTheTorrentAddonsInstalledInStremio(t *testing.T) {
	h := NewHarness(t, HarnessOptions{Connected: true})
	installed, web := NewFakeAddons(), NewFakeAddons()
	t.Cleanup(installed.Stop)
	t.Cleanup(web.Stop)
	h.Title("tt32", []File{{Name: "Movie 1080p x264-NOT-INSTALLED", SizeGB: 2, Cap: 3 * MB}})
	h.Stremio.AddSwarm(hashOf(998), SwarmOptions{Cap: 3 * MB})
	installed.SetStreams("tt32", []File{{Name: "Movie 1080p x265-INSTALLED", SizeGB: 2, Hash: hashOf(998), Plain: true}}, 0)
	web.SetStreams("tt32", []File{{Name: "Watch on the web", URL: "https://example.com/watch"}}, 0)
	h.App.Install(installed.URL()+"/manifest.json", web.URL()+"/manifest.json")
	h.Start()
	list := h.Open("tt32")
	h.Expect.Equal([]string{"Movie 1080p x265-INSTALLED"}, list.FileNames())
	for _, r := range list.Rows {
		h.Expect.True(!r.Has("url"), "a web link from an installed add-on is not FastPick's to list")
	}
}

func TestWhenNoAddonAnswersTheListSaysSoInsteadOfStayingEmpty(t *testing.T) {
	h := NewHarness(t, HarnessOptions{})
	h.Start()
	h.Addons.Stop()
	list := h.Open("tt33", "movie")
	h.Expect.Equal(1, len(list.Rows))
	h.Expect.Match(`❌ no sources`, list.Rows[0].Name())
	h.Expect.Match(`couldn't reach your torrent add-ons`, list.Rows[0].Title())
}
