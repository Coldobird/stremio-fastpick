<div align="center">

<img src="assets/logo.png" width="96" alt="">

# FastPick

**Stremio sources tested on your internet. The best one for your connection goes first.**

[Download FastPick-Setup.exe](https://github.com/Coldobird/stremio-fastpick/releases/latest/download/FastPick-Setup.exe)

</div>

## Get started

1. [Download FastPick-Setup.exe](https://github.com/Coldobird/stremio-fastpick/releases/latest/download/FastPick-Setup.exe) and open it.
2. Click **Install** when Stremio asks.

Setup takes a few seconds and needs no admin rights. (On PCs where only an administrator may change Stremio's settings, Windows asks once; say no and FastPick can't update its list or see your add-ons.) FastPick has no window: open it from the Start menu to change its settings.

**Windows 10/11 · Stremio 5 desktop app**

FastPick starts with Windows from then on. To update it, run the newest FastPick-Setup.exe.

FastPick isn't code-signed yet, so your browser or Windows may warn that it's unknown. Choose **Keep**, or **More info → Run anyway**.

## What it does

When you open a movie or episode, FastPick has Stremio download a small part of the sources and measures their real speed. The best quality that downloads at least twice as fast as it plays goes first, marked ⭐ ✅.

<p align="center"><img src="docs/screenshots/stremio-list.png" width="320" alt="FastPick's list in Stremio: a 1080p source marked Plays smoothly at 2.1x the speed it needs goes first, slower ones below"></p>

- The list updates by itself while testing goes on.
- Testing stops when you press play.
- Dead sources and samples are marked and moved down.
- It can check which files have the audio language you want, and put those first or show only those.
- It tests the torrent add-ons you have installed in Stremio, with their settings, or Torrentio if it can't tell.

You choose the audio language on FastPick's settings page. Open it from the Start menu, or in Stremio go to **Add-ons → FastPick → Configure**. Stremio warns that you are leaving it the first time: tick **Trust this site forever** and it won't ask again.

<p align="center"><img src="docs/screenshots/settings.png" width="360" alt="FastPick settings: audio language, and what to do with sources that have it"></p>

<details>
<summary><strong>Reading the list</strong></summary>

| Verdict | Meaning |
|---|---|
| ✅ Plays smoothly | Downloads at least 2× faster than it plays |
| 🟡 Might pause | Fast enough, but only just |
| ⏳ Let it load ~… first | Wait about the time shown before you press play |
| 🐢 Too slow | Would keep stopping |
| ❌ No data / Nobody is seeding | This source sent nothing. Try another one. |
| ⚠️ Probably not this video | A sample or an extra from a pack |

The ⭐ is FastPick's current first choice. While testing is still going on it may not be confirmed yet, so pick a ✅ row when there is one. The ℹ️ Info row at the top shows how long testing still takes.

**Audio language** (for example Português): 🗣️PT = checked, the file has it · 🗣️PT? = only the title says so · 🔇PT = checked, it doesn't.

</details>

<details>
<summary><strong>Options</strong></summary>

Put optional settings in a file named `config.json` in `%LOCALAPPDATA%\Programs\FastPick`, then run FastPick-Setup.exe again (or restart your PC):

```json
{ "maxHeight": 2160, "autoRefresh": false }
```

| Option | Default | What it does |
|---|---|---|
| `maxHeight` | `1080` | Highest resolution to include. `2160` includes 4K. |
| `autoRefresh` | `true` | Update the list in Stremio by itself and find your installed add-ons. With `false`, the list waits up to 15 s for results, and FastPick uses Torrentio. |

In Notepad, choose **Save as type → All files**, or Windows names the file `config.json.txt`.

</details>

<details>
<summary><strong>Privacy and the auto-update</strong></summary>

FastPick runs on your PC. The tests use some of your internet data and, like any torrent, connect you to the people sharing the files. Apart from that it only talks to your torrent add-ons, to Cinemeta (for the length of the video) and to public torrent trackers (for seeder counts).

To update the list and see which add-ons you have installed, FastPick uses a debug port of the Stremio window that FastPick turns on. Only programs on your PC can reach it (127.0.0.1:9223), and they could also use it to control the Stremio window. If the list says **no auto-update**, close and reopen Stremio. Turn it off with `"autoRefresh": false`.

</details>

<details>
<summary><strong>Troubleshooting</strong></summary>

- **"Stremio's streaming server is not running"**: restart Stremio, or check **Settings → Streaming**.
- **"No data from any source"**: check your internet, then try another title.
- **The list doesn't update by itself**: close and reopen Stremio. Still not? Run FastPick-Setup.exe again.
- **FastPick isn't in Stremio**: open http://127.0.0.1:7777/manifest.json. If it loads, paste that address into the search box on Stremio's **Add-ons** page and click **Install**. If not, run FastPick-Setup.exe again.
- **What happened?** http://127.0.0.1:7777/log shows FastPick's log.

</details>

<details>
<summary><strong>Run from source (macOS, Linux)</strong></summary>

Needs [Go](https://go.dev/dl/) 1.27 or newer. [Download the ZIP](https://github.com/Coldobird/stremio-fastpick/archive/refs/heads/main.zip), run `go build -o fastpick .` and then `./fastpick --serve` in the folder, and paste `http://127.0.0.1:7777/manifest.json` into the search box on Stremio's **Add-ons** page. Settings and the log are kept next to the program. On macOS and Linux the list doesn't update by itself, and FastPick needs `lsof` to notice playback. Not tested there yet.

</details>

## Support

FastPick is free. If it saves you some buffering and you'd like to chip in:

**[GitHub Sponsors](https://github.com/sponsors/Coldobird)** (card, from anywhere)

**Pix** (chave aleatória): `f112d41c-a70d-4209-a8ad-6cb607387810`

## Uninstall

In Windows **Settings → Apps**, uninstall **FastPick (Stremio add-on)**. Then remove it in Stremio: **Add-ons → FastPick → Uninstall**.

<sub>Not in Stremio's add-on catalog: it has to run on your PC to test your connection. Developers: `go test ./...`, `tools/build.ps1` (needs [Inno Setup](https://jrsoftware.org/isdl.php)), and [how it works](docs/how-it-works.md). MIT license. Not affiliated with Stremio or Torrentio.</sub>
