<div align="center">

<img src="assets/logo.png" width="96" alt="">

# FastPick

**Stremio sources tested on your internet. The best one for your connection goes first.**

[Download FastPick-Setup.exe](https://github.com/Coldobird/stremio-fastpick/releases/latest/download/FastPick-Setup.exe)

</div>

## Get started

1. [Download FastPick-Setup.exe](https://github.com/Coldobird/stremio-fastpick/releases/latest/download/FastPick-Setup.exe) and open it.
2. Click **Install** when Stremio asks.

That's it. FastPick has no window. It runs in the background and starts with Windows. To change its settings, open **FastPick** from the Start menu. To update, run the newest FastPick-Setup.exe.

- **Windows says FastPick is unknown?** It isn't code-signed yet. Choose **Keep**, or **More info → Run anyway**.
- **Windows asks for permission?** That happens on some PCs. Click **Yes** so the list in Stremio updates by itself. If you click **No**, tap the ℹ️ Info row to see new results.

**Needs Windows 10/11 and the Stremio 5 desktop app.**

## What it does

When you open a movie or episode, FastPick downloads a small part of each source through Stremio and measures its real speed. The best quality that downloads at least twice as fast as it plays goes first, marked ⭐ ✅.

<p align="center"><img src="docs/screenshots/stremio-list.png" width="320" alt="FastPick's list in Stremio: a 1080p source marked Plays smoothly at 2.1x the speed it needs goes first, slower ones below"></p>

- The list updates by itself while the test runs.
- Testing stops when you press play.
- Dead sources and samples move to the bottom.
- It tests the torrent add-ons you have installed in Stremio (or Torrentio if it can't find them).
- It can check which files have your audio language and put those first, or show only those.

Pick the audio language in FastPick's settings: from the Start menu, or in Stremio under **Add-ons → FastPick → Configure**. The first time, Stremio warns that you're leaving it. Tick **Trust this site forever**.

<p align="center"><img src="docs/screenshots/settings.png" width="360" alt="FastPick settings: audio language, and what to do with sources that have it"></p>

<details>
<summary><strong>Reading the list</strong></summary>

| Verdict | Meaning |
|---|---|
| ✅ Plays smoothly | Downloads at least 2× faster than it plays |
| 🟡 Might pause | Fast enough, but only just |
| ⏳ Let it load ~… first | Wait about that long before you press play |
| 🐢 Too slow | Would keep stopping |
| ❌ No data / Nobody is seeding | Nothing came in. Try another one. |
| ⚠️ Probably not this video | A sample or an extra from a pack |

⭐ is FastPick's current pick. It can change while testing runs, so prefer a ✅ row. The ℹ️ Info row at the top shows how long testing still takes.

**Audio language** (for example Português): 🗣️PT = the file has it · 🗣️PT? = only the title says so · 🔇PT = the file doesn't have it.

</details>

<details>
<summary><strong>Options</strong></summary>

Create a file named `config.json` in `%LOCALAPPDATA%\Programs\FastPick`, then run FastPick-Setup.exe again (or restart your PC):

```json
{ "maxHeight": 2160, "autoRefresh": false }
```

| Option | Default | What it does |
|---|---|---|
| `maxHeight` | `1080` | Highest resolution to test. `2160` includes 4K. |
| `autoRefresh` | `true` | Update the list in Stremio by itself and use your installed add-ons. With `false`, the list waits up to 15 s for results and only Torrentio is tested. |

In Notepad, set **Save as type** to **All files**, or the file ends up as `config.json.txt`.

</details>

<details>
<summary><strong>Privacy</strong></summary>

FastPick runs on your PC. The tests use some of your internet data and, like any torrent, connect you to the people sharing the files. Otherwise it only talks to your torrent add-ons, Cinemeta (for the video's length) and public torrent trackers (for seeder counts).

To update the list in Stremio, FastPick turns on a debug port in Stremio's window (127.0.0.1:9223). Only programs on your PC can reach it, but they could use it to control that window. `"autoRefresh": false` turns this off.

</details>

<details>
<summary><strong>Troubleshooting</strong></summary>

- **"Stremio's streaming server is not running"**: restart Stremio, or check **Settings → Streaming**.
- **"No data from any source"**: check your internet, then try another title.
- **The list says ⚠️ no auto-update**: do what that row says.
- **FastPick isn't in Stremio**: open http://127.0.0.1:7777/manifest.json. If it loads, paste that address into the search box on Stremio's **Add-ons** page and click **Install**. If it doesn't, run FastPick-Setup.exe again.
- **Something else?** http://127.0.0.1:7777/log shows what FastPick did.

</details>

<details>
<summary><strong>Run from source (macOS, Linux)</strong></summary>

Needs [Go](https://go.dev/dl/) 1.27 or newer. [Download the ZIP](https://github.com/Coldobird/stremio-fastpick/archive/refs/heads/main.zip), run `go build -o fastpick .` and then `./fastpick --serve` in that folder. Then paste `http://127.0.0.1:7777/manifest.json` into the search box on Stremio's **Add-ons** page. Settings and the log are kept next to the program. The list doesn't update by itself there, and FastPick needs `lsof` to notice playback. Not tested yet.

</details>

## Support

FastPick is free. If it saves you some buffering and you'd like to chip in:

**[GitHub Sponsors](https://github.com/sponsors/Coldobird)** (card, from anywhere)

**Pix** (chave aleatória): `f112d41c-a70d-4209-a8ad-6cb607387810`

## Uninstall

In Windows **Settings → Apps**, uninstall **FastPick (Stremio add-on)**. Then in Stremio: **Add-ons → FastPick → Uninstall**.

<sub>Not in Stremio's add-on catalog: it has to run on your PC to test your connection. Developers: `go test ./...`, `tools/build.ps1` (needs [Inno Setup](https://jrsoftware.org/isdl.php)), and [how it works](docs/how-it-works.md). MIT license. Not affiliated with Stremio or Torrentio.</sub>
