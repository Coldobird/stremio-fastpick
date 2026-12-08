// Entry point of FastPick.exe (built by tools/build-exe.mjs). Opened by you: installs or updates FastPick.
// --serve: runs FastPick from the install folder (started hidden at login). --uninstall: run by Windows Settings > Apps.
import path from 'node:path';
import { getAsset } from 'node:sea';
import { startFastPick } from './lib/main.mjs';
import { WindowsInstall } from './lib/windows-install.mjs';
import pkg from './package.json' with { type: 'json' };

const pressEnter = () => new Promise((resolve) => {
  console.log('\nPress Enter to close.');
  process.stdin.once('data', resolve);
  setTimeout(resolve, 120000);
});

async function main() {
  if (process.argv.includes('--serve')) {
    const dir = path.dirname(process.execPath);
    return startFastPick(dir, path.join(dir, 'logo.png'));
  }
  const install = new WindowsInstall({ version: pkg.version, logo: Buffer.from(getAsset('logo.png')) });
  console.log(`FastPick ${pkg.version}\n`);
  try {
    if (process.argv.includes('--uninstall')) await install.uninstall(console.log);
    else await install.install(console.log);
  } catch (e) { console.log(`Not done: ${e.message}`); }
  await pressEnter();
  process.exit(0);
}
main();
