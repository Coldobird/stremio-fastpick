// What FastPick.exe does when you open it: installs itself for this Windows user (no admin, no Node.js needed),
// starts now and at every login, and opens Stremio's install prompt. "Uninstall" in Windows Settings > Apps undoes it.
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync, spawn } from 'node:child_process';
import { enableRefreshSetting, disableRefreshSetting } from './stremio-ui.mjs';

const PORT = 7777;
const MANIFEST_URL = `http://127.0.0.1:${PORT}/manifest.json`;
const UNINSTALL_KEY = String.raw`HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\FastPick`;
// The name install.ps1 (the older ZIP install) also used, so the exe replaces that copy at login.
const STARTUP_NAME = 'FastPick (Stremio addon).vbs';
// Your settings and history, carried over from an older ZIP install.
const DATA_FILES = ['config.json', 'settings.json', 'show-history.json', 'fastpick-state.json'];
const STREMIO_EXE = path.join(process.env.LOCALAPPDATA || '', 'Programs', 'Stremio', 'stremio-shell-ng.exe');

const quiet = (cmd, args) => { try { return execFileSync(cmd, args, { windowsHide: true, stdio: ['ignore', 'pipe', 'ignore'] }).toString(); } catch { return ''; } };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const running = (image) => quiet('tasklist', ['/FI', `IMAGENAME eq ${image}`, '/NH']).toLowerCase().includes(image.toLowerCase());

export class WindowsInstall {
  // exe: the FastPick.exe being run; logo: the add-on's logo (PNG bytes), written next to the installed exe.
  constructor({ version, logo, exe = process.execPath, dir = path.join(process.env.LOCALAPPDATA || '', 'FastPick') }) {
    Object.assign(this, { version, logo, exe, dir });
    this.installedExe = path.join(dir, 'FastPick.exe');
    this.startupFile = path.join(process.env.APPDATA || '', 'Microsoft', 'Windows', 'Start Menu', 'Programs', 'Startup', STARTUP_NAME);
  }

  async install(say) {
    const firstTime = !fs.existsSync(this.installedExe) && !fs.existsSync(this.startupFile);
    const oldFolder = this.zipInstallFolder();
    await this.stopRunning();
    fs.mkdirSync(this.dir, { recursive: true });
    if (path.resolve(this.exe).toLowerCase() !== this.installedExe.toLowerCase()) {
      fs.copyFileSync(this.exe, this.installedExe);
      // A downloaded file is marked as coming from the internet; without the mark Windows does not ask again at login.
      try { fs.unlinkSync(`${this.installedExe}:Zone.Identifier`); } catch {}
    }
    fs.writeFileSync(path.join(this.dir, 'logo.png'), this.logo);
    if (oldFolder) for (const f of DATA_FILES) {
      const from = path.join(oldFolder, f); const to = path.join(this.dir, f);
      if (fs.existsSync(from) && !fs.existsSync(to)) fs.copyFileSync(from, to);
    }
    // Starts hidden at login. (UTF-16 file: the folder path may have accents.)
    const vbs = `' Starts the FastPick Stremio add-on hidden at login (${MANIFEST_URL})\r\nCreateObject("WScript.Shell").Run """${this.installedExe}"" --serve", 0, False\r\n`;
    fs.writeFileSync(this.startupFile, '﻿' + vbs, 'utf16le');
    this.register();
    const settingAdded = await enableRefreshSetting();

    spawn(this.installedExe, ['--serve'], { detached: true, stdio: 'ignore', windowsHide: true }).unref();
    if (!(await this.waitForVersion())) throw new Error(`FastPick did not start. Its log is in ${this.dir}`);
    say(`FastPick ${this.version} is running and starts with Windows.`);

    // Stremio reads the setting that lets FastPick update its list only when it starts.
    const restart = settingAdded && running('stremio-shell-ng.exe');
    if (restart) {
      quiet('taskkill', ['/F', '/IM', 'stremio-shell-ng.exe']);
      quiet('taskkill', ['/F', '/IM', 'stremio-runtime.exe']); // the streaming server can outlive the app
      await sleep(1500);
      say('Stremio was restarted once so FastPick can update its list.');
    }
    if (firstTime) {
      spawn('rundll32', ['url.dll,FileProtocolHandler', `stremio://127.0.0.1:${PORT}/manifest.json`], { detached: true, stdio: 'ignore' }).unref();
      say('In Stremio, click Install.');
    } else if (restart && fs.existsSync(STREMIO_EXE)) spawn(STREMIO_EXE, [], { detached: true, stdio: 'ignore' }).unref();
  }

  async uninstall(say) {
    quiet('taskkill', ['/F', '/IM', 'FastPick.exe', '/FI', `PID ne ${process.pid}`]);
    fs.rmSync(this.startupFile, { force: true });
    quiet('reg', ['delete', UNINSTALL_KEY, '/f']);
    await disableRefreshSetting();
    if (path.resolve(this.exe).toLowerCase().startsWith(this.dir.toLowerCase() + path.sep)) {
      // This exe is in the folder: it is removed just after this window closes.
      spawn('cmd', ['/d', '/s', '/c', `"ping -n 4 127.0.0.1 >nul & rmdir /s /q "${this.dir}""`],
        { detached: true, stdio: 'ignore', windowsHide: true, windowsVerbatimArguments: true }).unref();
    } else fs.rmSync(this.dir, { recursive: true, force: true });
    say('FastPick is removed. In Stremio, remove it too: Add-ons > FastPick > Uninstall.');
  }

  // The folder of an older install made with install.ps1 (it starts node with that folder's server.mjs).
  zipInstallFolder() {
    try { return fs.readFileSync(this.startupFile, 'utf16le').match(/CurrentDirectory = "([^"]+)"/)?.[1] || null; } catch { return null; }
  }

  // Stops the FastPick that is running (this exe, or node from an older ZIP install); fails if another program has the port.
  async stopRunning() {
    const owner = quiet('powershell', ['-NoProfile', '-Command',
      `$c = Get-NetTCPConnection -LocalPort ${PORT} -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1; if ($c) { Get-CimInstance Win32_Process -Filter "ProcessId=$($c.OwningProcess)" | Select-Object ProcessId, Name, CommandLine | ConvertTo-Json -Compress }`]).trim();
    if (!owner) return;
    const p = JSON.parse(owner);
    const isFastPick = /^fastpick\.exe$/i.test(p.Name) || (/^node\.exe$/i.test(p.Name) && /server\.mjs/i.test(p.CommandLine || ''));
    if (!isFastPick) throw new Error(`Port ${PORT} is used by ${p.Name}. Close it and open FastPick.exe again.`);
    quiet('taskkill', ['/F', '/PID', String(p.ProcessId)]);
    // Until it is gone, its exe cannot be replaced.
    for (let i = 0; i < 20 && quiet('tasklist', ['/FI', `PID eq ${p.ProcessId}`, '/NH']).includes(String(p.ProcessId)); i++) await sleep(250);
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
}
