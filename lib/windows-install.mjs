// What FastPick.exe does when you open it: installs itself for this Windows user (no admin, no Node.js needed),
// starts now and at every login (Windows' Run list; the exe has no window), and opens Stremio's install prompt.
// "Uninstall" in Windows Settings > Apps undoes it.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execFileSync, spawn } from 'node:child_process';
import { enableRefreshSetting, disableRefreshSetting } from './stremio-ui.mjs';

const PORT = 7777;
const MANIFEST_URL = `http://127.0.0.1:${PORT}/manifest.json`;
const RUN_KEY = String.raw`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`;
const RUN_NAME = 'FastPick';
const UNINSTALL_KEY = String.raw`HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\FastPick`;
// Start-up script of versions before 1.1.1 (antivirus programs flag hidden scripts there); removed when found.
const OLD_STARTUP_FILE = path.join(process.env.APPDATA || '', 'Microsoft', 'Windows', 'Start Menu', 'Programs', 'Startup', 'FastPick (Stremio addon).vbs');
// Install folder of FastPick.exe 1.1.0; moved to the usual place for per-user apps.
const OLD_EXE_FOLDER = path.join(process.env.LOCALAPPDATA || '', 'FastPick');
// Your settings and history, carried over from an install made from source (install.ps1) or FastPick.exe 1.1.0.
const DATA_FILES = ['config.json', 'settings.json', 'show-history.json', 'fastpick-state.json'];
const STREMIO_EXE = path.join(process.env.LOCALAPPDATA || '', 'Programs', 'Stremio', 'stremio-shell-ng.exe');

const quiet = (cmd, args) => { try { return execFileSync(cmd, args, { windowsHide: true, stdio: ['ignore', 'pipe', 'ignore'] }).toString(); } catch { return ''; } };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const running = (filter) => /^"/m.test(quiet('tasklist', ['/FI', filter, '/FO', 'CSV', '/NH']));
const openLink = (url) => spawn('rundll32', ['url.dll,FileProtocolHandler', url], { detached: true, stdio: 'ignore' }).unref();
const regValue = (key, name) => quiet('reg', ['query', key, '/v', name]).match(/REG_SZ\s+(.*)/)?.[1]?.trim() || '';

export class WindowsInstall {
  // exe: the FastPick.exe being run; logo: the add-on's logo (PNG bytes), written next to the installed exe.
  constructor({ version, logo, exe = process.execPath, dir = path.join(process.env.LOCALAPPDATA || '', 'Programs', 'FastPick') }) {
    Object.assign(this, { version, logo, exe, dir });
    this.installedExe = path.join(dir, 'FastPick.exe');
  }

  // Returns what to tell you (lines).
  async install() {
    const said = [];
    const startCommand = regValue(RUN_KEY, RUN_NAME);
    const firstTime = !fs.existsSync(this.installedExe) && !startCommand && !fs.existsSync(OLD_STARTUP_FILE);
    const sourceFolder = startCommand.match(/"([^"]+)\\server\.mjs"/i)?.[1]
      || (() => { try { return fs.readFileSync(OLD_STARTUP_FILE, 'utf16le').match(/CurrentDirectory = "([^"]+)"/)?.[1]; } catch { return null; } })();
    await this.stopRunning();
    fs.mkdirSync(this.dir, { recursive: true });
    for (const from of [sourceFolder, OLD_EXE_FOLDER]) if (from && fs.existsSync(from)) for (const f of DATA_FILES) {
      const to = path.join(this.dir, f);
      if (fs.existsSync(path.join(from, f)) && !fs.existsSync(to)) fs.copyFileSync(path.join(from, f), to);
    }
    fs.rmSync(OLD_EXE_FOLDER, { recursive: true, force: true });
    if (path.resolve(this.exe).toLowerCase() !== this.installedExe.toLowerCase()) {
      fs.copyFileSync(this.exe, this.installedExe);
      // A downloaded file is marked as coming from the internet; without the mark Windows does not ask again at login.
      try { fs.unlinkSync(`${this.installedExe}:Zone.Identifier`); } catch {}
    }
    fs.writeFileSync(path.join(this.dir, 'logo.png'), this.logo);
    fs.rmSync(OLD_STARTUP_FILE, { force: true });
    quiet('reg', ['add', RUN_KEY, '/v', RUN_NAME, '/t', 'REG_SZ', '/d', `"${this.installedExe}" --serve`, '/f']);
    this.register();
    const settingAdded = await enableRefreshSetting();

    spawn(this.installedExe, ['--serve'], { detached: true, stdio: 'ignore' }).unref();
    if (!(await this.waitForVersion())) throw new Error(`FastPick did not start. Its log is in ${this.dir}`);
    said.push(`FastPick ${this.version} is running and starts with Windows.`);

    // Stremio reads the setting that lets FastPick update its list only when it starts.
    const restart = settingAdded && running('IMAGENAME eq stremio-shell-ng.exe');
    if (restart) {
      quiet('taskkill', ['/F', '/IM', 'stremio-shell-ng.exe']);
      quiet('taskkill', ['/F', '/IM', 'stremio-runtime.exe']); // the streaming server can outlive the app
      await sleep(1500);
      said.push('Stremio was restarted once so FastPick can update its list.');
    }
    if (firstTime) {
      openLink(`stremio://127.0.0.1:${PORT}/manifest.json`);
      said.push('In Stremio, click Install.');
    } else if (restart && fs.existsSync(STREMIO_EXE)) spawn(STREMIO_EXE, [], { detached: true, stdio: 'ignore' }).unref();
    return said;
  }

  async uninstall() {
    quiet('taskkill', ['/F', '/IM', 'FastPick.exe', '/FI', `PID ne ${process.pid}`]);
    quiet('reg', ['delete', RUN_KEY, '/v', RUN_NAME, '/f']);
    fs.rmSync(OLD_STARTUP_FILE, { force: true });
    quiet('reg', ['delete', UNINSTALL_KEY, '/f']);
    await disableRefreshSetting();
    if (path.resolve(this.exe).toLowerCase().startsWith(this.dir.toLowerCase() + path.sep)) {
      // This exe is in the folder: it is removed just after this exe ends.
      spawn('cmd', ['/d', '/s', '/c', `"ping -n 4 127.0.0.1 >nul & rmdir /s /q "${this.dir}""`],
        { detached: true, stdio: 'ignore', windowsHide: true, windowsVerbatimArguments: true }).unref();
    } else fs.rmSync(this.dir, { recursive: true, force: true });
    return ['FastPick is removed from this PC.', 'In Stremio, remove it too: Add-ons > FastPick > Uninstall.'];
  }

  // Stops the FastPick that is running (this exe, or node running it from source); fails if another program has the port.
  async stopRunning() {
    const pid = quiet('netstat', ['-ano', '-p', 'TCP']).match(new RegExp(String.raw`^\s*TCP\s+\S+:${PORT}\s+\S+\s+LISTENING\s+(\d+)`, 'm'))?.[1];
    if (!pid) return;
    const m = await fetch(MANIFEST_URL, { signal: AbortSignal.timeout(2000) }).then((r) => r.json(), () => null);
    if (m?.id !== 'local.fastpick') {
      const name = quiet('tasklist', ['/FI', `PID eq ${pid}`, '/FO', 'CSV', '/NH']).split(',')[0]?.replace(/"/g, '').trim() || `process ${pid}`;
      throw new Error(`Port ${PORT} is used by ${name}. Close it and open FastPick.exe again.`);
    }
    quiet('taskkill', ['/F', '/PID', pid]);
    // Until it is gone, its exe cannot be replaced.
    for (let i = 0; i < 20 && running(`PID eq ${pid}`); i++) await sleep(250);
  }

  register() {
    const add = (name, type, value) => quiet('reg', ['add', UNINSTALL_KEY, '/v', name, '/t', type, '/d', String(value), '/f']);
    add('DisplayName', 'REG_SZ', 'FastPick (Stremio add-on)');
    add('DisplayVersion', 'REG_SZ', this.version);
    add('Publisher', 'REG_SZ', 'Coldobird');
    add('URLInfoAbout', 'REG_SZ', 'https://github.com/Coldobird/stremio-fastpick');
    add('DisplayIcon', 'REG_SZ', this.installedExe);
    add('InstallLocation', 'REG_SZ', this.dir);
    add('UninstallString', 'REG_SZ', `"${this.installedExe}" --uninstall`);
    add('NoModify', 'REG_DWORD', 1);
    add('NoRepair', 'REG_DWORD', 1);
    add('EstimatedSize', 'REG_DWORD', Math.round(fs.statSync(this.installedExe).size / 1024));
  }

  async waitForVersion() {
    for (let i = 0; i < 30; i++) {
      await sleep(500);
      const m = await fetch(MANIFEST_URL, { signal: AbortSignal.timeout(2000) }).then((r) => r.json(), () => null);
      if (m?.id === 'local.fastpick' && m.version === this.version) return true;
    }
    return false;
  }

  // FastPick.exe has no window: what happened is shown as a small page in your browser.
  static report(title, lines, logo) {
    const esc = (s) => String(s).replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);
    const file = path.join(os.tmpdir(), 'FastPick.html');
    fs.writeFileSync(file, `<!doctype html><meta charset="utf-8"><title>${esc(title)}</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:15vh auto;padding:0 1rem;color:#222}
img{width:64px;height:64px}h1{font-size:1.4rem;margin:.5rem 0}@media(prefers-color-scheme:dark){body{background:#1b1b1f;color:#eee}}</style>
<img src="data:image/png;base64,${logo.toString('base64')}" alt=""><h1>${esc(title)}</h1>${lines.map((l) => `<p>${esc(l)}</p>`).join('')}`);
    openLink(file);
  }
}
