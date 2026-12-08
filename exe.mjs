// Entry point of FastPick.exe (built by tools/build-exe.mjs; it has no window). Opened by you: installs or updates
// FastPick and shows the result in your browser. --serve: runs FastPick from the install folder (at login).
// --uninstall: run by Windows Settings > Apps.
import path from 'node:path';
import { getAsset } from 'node:sea';
import { startFastPick } from './lib/main.mjs';
import { WindowsInstall } from './lib/windows-install.mjs';
import pkg from './package.json' with { type: 'json' };

async function main() {
  if (process.argv.includes('--serve')) {
    const dir = path.dirname(process.execPath);
    return startFastPick(dir, path.join(dir, 'logo.png'));
  }
  const logo = Buffer.from(getAsset('logo.png'));
  const install = new WindowsInstall({ version: pkg.version, logo });
  const uninstalling = process.argv.includes('--uninstall');
  try {
    const lines = uninstalling ? await install.uninstall() : await install.install();
    WindowsInstall.report(uninstalling ? 'FastPick removed' : `FastPick ${pkg.version} installed`, lines, logo);
  } catch (e) {
    WindowsInstall.report(uninstalling ? 'FastPick was not removed' : 'FastPick was not installed', [e.message], logo);
  }
  process.exit(0);
}
main();
