<p align="center"><img src="assets/logo.png" width="96" alt=""></p>

# FastPick

A Stremio add-on that helps you choose which Torrentio source to play. It tests the sources on your own internet connection and puts first the best quality that is most likely to play without buffering.

## How it works

When you open a movie or an episode, FastPick asks Stremio to download a small part of several sources and measures how fast each one really is. It then tests the best ones one at a time, until it finds one that downloads at least twice as fast as it plays. That one goes first, marked ⭐ and ✅.

The list shows up in a few seconds and updates by itself while testing goes on. Testing stops when you start watching.

FastPick runs on your PC. The tests use some of your internet data and, like any torrent, connect you to the people sharing the files. Apart from that, FastPick only talks to Torrentio and Cinemeta, like Stremio does.

## What you need

- Windows 10 or 11 with the Stremio desktop app (version 5)
- Node.js 20.10 or newer, from [nodejs.org](https://nodejs.org)

For macOS and Linux, see [Other systems](#other-systems).

## Install

1. On this page, click **Code → Download ZIP**. Right-click the downloaded file, choose **Extract All**, and pick a folder you'll keep, such as `Documents\FastPick`.
2. Open that folder, right-click `install.ps1` (it may show as just `install`) and choose **Run with PowerShell**. On Windows 11 you may have to click **Show more options** first.
3. Stremio opens and asks to install FastPick. Click **Install**.
4. Close Stremio completely and open it again, so the list can update itself.

FastPick now starts with Windows, in the background. If you move the folder, run `install.ps1` again.

If step 2 doesn't work: open the folder, type `powershell` in the address bar and press Enter. In the window that opens, paste this and press Enter:

```
powershell -NoProfile -ExecutionPolicy Bypass -File .\install.ps1
```

## Reading the list

Pick a row marked ✅ when there is one. The ⭐ is FastPick's current first choice, but while testing is still going on it can be a source that isn't confirmed yet.

| Verdict | Meaning |
|---|---|
| ✅ Plays smoothly | Downloads at least 2× faster than it plays |
| 🟡 Might pause | Fast enough, but only just |
| ⏳ Let it load ~… first | Too slow to start right away. Wait about the time shown before you press play. |
| 🐢 Too slow | Would keep stopping |
| ❌ No data / Nobody is seeding | This source sent nothing. Try another one. |
| ⚠️ Probably not this video | A sample or an extra from a pack |

The ℹ️ Info row at the top shows how long testing still takes. It goes away when testing is done.

## Audio language

In Stremio, open **Add-ons → FastPick → Configure** and pick a language, for example Português. Then choose whether sources with it are only marked, put first, or the only ones shown. If no source has the language, all of them are shown.

FastPick checks the real audio tracks of the files it tests. For Portuguese:

- 🗣️PT: checked, the file has it
- 🗣️PT?: only the title says so
- 🔇PT: checked, the file doesn't have it

## Auto-update of the list

Stremio doesn't ask an add-on again once it has the list. To update it, FastPick connects to the Stremio window through a debug port that the installer turns on. Only programs on your PC can use that port (127.0.0.1:9223). Other programs on your PC could also use it to control the Stremio window.

If the list says **no auto-update**, a Stremio update turned the port off. FastPick turns it back on: close Stremio completely and open it again.

To stop the auto-update, set `autoRefresh` to `false` in `config.json` (see below). The list then waits up to 15 seconds for the test results before it shows up.

## Other options

These settings are optional. Put them in a file named `config.json` in the FastPick folder, for example:

```json
{ "maxHeight": 2160, "autoRefresh": false }
```

To create the file in Notepad, choose **Save as type → All files** and name it `config.json`, or Windows saves it as `config.json.txt`.

| Option | Default | What it does |
|---|---|---|
| `maxHeight` | `1080` | Highest video resolution to include. Use `2160` to include 4K sources. |
| `autoRefresh` | `true` | Update the list in Stremio by itself (see above). |
| `torrentioConfig` | `""` | Your Torrentio settings: only the part between `torrentio.strem.fun/` and `/manifest.json` of your Torrentio link, for example `providers=yts,eztv`. Leave it empty for Torrentio's defaults. |

After changing `config.json`, run `install.ps1` again to restart FastPick.

## Other systems

On macOS and Linux, run `npm start` in the FastPick folder and keep it running. Then paste `http://127.0.0.1:7777/manifest.json` into the search box on Stremio's **Add-ons** page and click **Install**. The list doesn't update by itself there, so it waits for the test results. FastPick needs `lsof` to notice when you start watching. These systems haven't been tested yet.

## Uninstall

1. Run `uninstall.ps1` the same way as the installer. It stops FastPick, removes it from startup and turns Stremio's debug port off.
2. In Stremio, open **Add-ons → FastPick** and click **Uninstall**.
3. Delete the folder.

## Troubleshooting

- **"Stremio's streaming server is not running".** Restart Stremio. If it stays, check **Settings → Streaming** in Stremio.
- **"No data from any source".** Check your internet connection, then try another title.
- **The list never updates by itself.** Close Stremio completely and open it again. If that doesn't help, run `install.ps1` again.
- **FastPick doesn't show up in Stremio.** Open http://127.0.0.1:7777/manifest.json in your browser. If you see text with `local.fastpick`, paste that address into the search box on Stremio's **Add-ons** page and click **Install**. If the page doesn't open, run `install.ps1` again. To see the error, open PowerShell in the folder (as in [Install](#install)) and run `npm.cmd start`.
- **What happened during a test?** http://127.0.0.1:7777/log shows FastPick's log.

## Why it isn't in Stremio's add-on catalog

FastPick has to run on your PC to measure your connection, so it has no public web address. The catalogs only list add-ons that have one.

## For developers

`npm test` runs the tests (no internet needed). How the test works inside: [docs/how-it-works.md](docs/how-it-works.md).

## License

MIT, see [LICENSE](LICENSE). Not affiliated with Stremio or Torrentio.
