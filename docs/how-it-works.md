# How FastPick works (for developers)

FastPick is a local Stremio add-on that takes the results of your torrent add-ons (the stream add-ons installed in the Stremio app, or Torrentio when it cannot tell), measures each torrent's real download speed through Stremio's
own streaming server, and lists first the best quality that will play without buffering.

- Install URL: `http://127.0.0.1:7777/manifest.json`
- Installed by FastPick-Setup.exe (Inno Setup, `installer/fastpick.iss`) to `%LOCALAPPDATA%\Programs\FastPick` (its files, log and settings) and started at login by
  the `FastPick` value in `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` (the exe has no window; `FastPick.exe --setup` writes it)
- Log (requests, sessions, playback self-checks, watchdog): `fastpick-log.jsonl`, also at `/log`
- Tests: `go test ./...` (runs against HTTP fakes of Stremio's server and Torrentio; no internet needed)

## How a test works (`session.go`)

1. **Parallel step** (`parallelSec`): the best-quality and the lightest files download at once. They share the line,
   so each speed is only a floor; this step finds dead swarms and connects peers.
2. **Solo step**: in quality order, each plausible file downloads alone (other test torrents removed) until it reaches
   `margin` (2×) the speed playback needs (3 readings if it is clearly fast, 6 if it is a close call). The first one
   that does is the ⭐ pick. Files needing more than the line has ever delivered are tested last, not skipped.
3. The answer goes to Stremio when the best is confirmed or at `firstAnswerMs`; testing continues in the background.
   Reopening the title shows the updated list. Results are cached per torrent for `speedCacheMs` (10 min).
4. The ⭐ pick keeps downloading for `warmSeconds`, so playback starts instantly (stopped when another title is
   opened, so it does not slow that title's test).

Stremio never asks an add-on again by itself, so FastPick refreshes the list in the app (`stremio_ui.go`).
When it can, FastPick answers as soon as the sources are known (~1 s: "🔄 Still testing" first, then the sources
in quality order) and refreshes the list when the test finishes, or when a confirmed ✅ pick replaces the ⭐. Only
if that title's page is open and nothing is playing. If the app cannot be reached, it waits for the result
(`firstAnswerMs`) instead. This uses a debug port on Stremio's WebView (127.0.0.1:9223, set for
Stremio only by `EnableRefreshSetting`). A refresh the app
does not answer is retried up to 3 times. If Stremio is open but the port is closed (a Stremio update can drop the
setting), FastPick puts the setting back and lists "ℹ️ Info · ⚠️ no auto-update · Restart Stremio" first. Where only an
administrator may change the setting, setup asks Windows once (`--refresh-setting`); without it, that row says to tap it
to reload the list. The installed add-ons are read from the app's own storage on disk (`stremio_storage.go`), so they
do not need the port. Info rows
are labelled "ℹ️ Info" so they do not look like sources.

**Settings** (Stremio → Add-ons → FastPick → Configure, i.e. `http://127.0.0.1:7777/configure`, saved in
`settings.json`): an audio language, and whether sources with it are only marked, put first, or the only ones
listed. A source's title gives a hint (flags, "Dublado"); files tested alone, and the pick, are checked for real
through Stremio's ffprobe (`/hlsv2/probe`). Rows show 🗣️PT (has it), 🗣️PT? (title says so), 🔇PT (checked, no). Checked per file (a season pack's episodes can
differ). "Dual Audio" and "MULTI" titles count as likely English; a "Legendado" title without a dub counts as the
original (English) audio, not Portuguese.

**Longer rounds:** while the title's page stays open in Stremio and nothing plays, every source better than the
⭐ that got somewhere (reached a quarter of its need, or was still speeding up) is tested alone again, each round
longer (10 s, 30 s, 60 s, then 120 s per source), for up to `longTestMaxSec` (15 min). Some swarms take a minute to
speed up (a West Wing pack: ~0.35 MB/s for 45 s, then 0.9). The list is refreshed when the first results come in,
when each round starts, and when a better ✅ pick is found. Leaving the page stops the test.

**Slow sources:** when none of the top sources measures well early, or a second round starts, the status row turns
into "🐢 slow sources · Finding a good one may take a few minutes". Shows found slow are remembered for 30 days
(`show-history.json`), so their next episodes say it right away. Audio probes run only on sources at least half as
fast as they need, and a probe FastPick gives up on is stopped (Stremio's own ffprobe would keep the torrent
downloading for 2 minutes).

A Cinemeta runtime that cannot be right (The West Wing: "1 min") is ignored for a typical length.

Testing stops when playback starts (a player process connected to the streaming server) and when another title
is opened. If Stremio's streaming server dies while the app is open, the watchdog restarts it.

## Files

The Go code is in `internal/fastpick` (package `fastpick`); `main.go` is the program.

| File | Role |
|---|---|
| `main.go` | FastPick.exe: `--serve`, `--setup`, `--uninstall`, or (no options) open the settings page |
| `setup_windows.go` | What the installer runs: start-up entry, settings carried over from older installs, Stremio prompt |
| `start.go` | Starts FastPick: config, log, monitors, HTTP server |
| `app.go` | HTTP routes, one test per title, list refreshes |
| `session.go` | The speed test (`SpeedTest`) |
| `speed.go` | Speed estimate, measurement run, line capacity, per-torrent cache |
| `quality.go` | Parsing add-on rows, visible-quality score |
| `present.go` | Row texts shown in Stremio |
| `stremio.go` | Stremio streaming-server client, warm pre-loading |
| `sources.go` | Torrent add-ons, Cinemeta, tracker scrape |
| `monitors.go` | Playback detection, server watchdog, prediction self-check |
| `settings.go`, `configure.go` | Settings, show history, the settings page |
| `audio.go`, `languages.go` | Audio-language hints, probes and ranking |
| `stremio_ui.go`, `stremio_storage.go`, `platform_*.go` | Refreshes the list in the Stremio app; reads its installed add-ons; Windows-specific bits |
| `config.go` | Options and their defaults (`config.json`) |
| `installer/fastpick.iss`, `tools/build.ps1` | The setup, and the build of both exes; pushing a `v*` tag builds and releases them on GitHub |
