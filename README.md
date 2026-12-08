<div align="center">

<img src="assets/logo.png" width="96" alt="">

# FastPick

**Stremio sources tested on your internet. The best one for your connection goes first.**

[Download FastPick.exe](https://github.com/Coldobird/stremio-fastpick/releases/latest/download/FastPick.exe)

</div>

## Get started

1. [Download FastPick.exe](https://github.com/Coldobird/stremio-fastpick/releases/latest/download/FastPick.exe) and open it.
2. Click **Install** when Stremio asks.

**Windows 10/11 · Stremio 5 desktop app**

FastPick starts with Windows from then on. To update it, download and open the new FastPick.exe.

FastPick isn't code-signed yet, so your browser or Windows may warn that it's unknown. Choose **Keep**, or **More info → Run anyway**.

## What it does

When you open a movie or episode, FastPick downloads a small part of each Torrentio source through Stremio and measures its real speed. The best quality that downloads at least twice as fast as it plays goes first, marked ⭐ ✅.

- The list updates by itself while testing goes on.
- Testing stops when you press play.
- Dead sources and samples are marked and moved down.
- It can check the audio language of the files.
- It uses Torrentio, or any torrent add-ons you paste in.

Both are set in Stremio: **Add-ons → FastPick → Configure**.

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

Put optional settings in a file named `config.json` in `%LOCALAPPDATA%\Programs\FastPick`, then open FastPick.exe again:

```json
{ "maxHeight": 2160, "autoRefresh": false }
```

| Option | Default | What it does |
|---|---|---|
| `maxHeight` | `1080` | Highest resolution to include. `2160` includes 4K. |
| `autoRefresh` | `true` | Update the list in Stremio by itself. With `false`, the list waits up to 15 s for results. |
| `torrentioConfig` | `""` | Your Torrentio settings: the part of your Torrentio link between `torrentio.strem.fun/` and `/manifest.json`. |

In Notepad, choose **Save as type → All files**, or Windows names the file `config.json.txt`.

</details>

<details>
<summary><strong>Privacy and the auto-update</strong></summary>

FastPick runs on your PC. The tests use some of your internet data and, like any torrent, connect you to the people sharing the files. Apart from that it only talks to Torrentio and Cinemeta, like Stremio does.

To update the list, FastPick uses a debug port of the Stremio window that FastPick turns on. Only programs on your PC can reach it (127.0.0.1:9223), and they could also use it to control the Stremio window. If the list says **no auto-update**, close and reopen Stremio. Turn it off with `"autoRefresh": false`.

</details>

<details>
<summary><strong>Troubleshooting</strong></summary>

- **"Stremio's streaming server is not running"**: restart Stremio, or check **Settings → Streaming**.
- **"No data from any source"**: check your internet, then try another title.
- **The list doesn't update by itself**: close and reopen Stremio. Still not? Open FastPick.exe again.
- **FastPick isn't in Stremio**: open http://127.0.0.1:7777/manifest.json. If it loads, paste that address into the search box on Stremio's **Add-ons** page and click **Install**. If not, open FastPick.exe again.
- **What happened?** http://127.0.0.1:7777/log shows FastPick's log.

</details>

<details>
<summary><strong>Run from source (macOS, Linux)</strong></summary>

Needs [Node.js](https://nodejs.org) 20.10 or newer. [Download the ZIP](https://github.com/Coldobird/stremio-fastpick/archive/refs/heads/main.zip), run `npm start` in the folder, then paste `http://127.0.0.1:7777/manifest.json` into the search box on Stremio's **Add-ons** page. On Windows, `install.ps1` starts it with Windows instead. On macOS and Linux the list doesn't update by itself, and FastPick needs `lsof` to notice playback. Not tested there yet.

</details>

## Support

FastPick is free. If it saves you some buffering and you'd like to chip in:

**[GitHub Sponsors](https://github.com/sponsors/Coldobird)** (card, from anywhere)

**Pix** (chave aleatória): `f112d41c-a70d-4209-a8ad-6cb607387810`

## Uninstall

In Windows **Settings → Apps**, uninstall **FastPick (Stremio add-on)**. Then remove it in Stremio: **Add-ons → FastPick → Uninstall**.

<sub>Not in Stremio's add-on catalog: it has to run on your PC to test your connection. Developers: `npm test`, `npm run build:exe`, and [how it works](docs/how-it-works.md). MIT license. Not affiliated with Stremio or Torrentio.</sub>
