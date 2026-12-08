// Builds dist/FastPick.exe: FastPick bundled into one file and packed into Node's single-executable format, with
// the logo as its icon. Needs Node 25.5+ on Windows (the exe embeds the node.exe that runs this) and `npm install`.
// Usage: npm run build:exe
import fs from 'node:fs';
import { execFileSync } from 'node:child_process';
import { build } from 'esbuild';
import { rcedit } from 'rcedit';

const pkg = JSON.parse(fs.readFileSync('package.json', 'utf8'));
const DIST = 'dist';
fs.rmSync(DIST, { recursive: true, force: true });
fs.mkdirSync(DIST);

// 1. One CommonJS file (what the single-executable format runs).
await build({ entryPoints: ['exe.mjs'], bundle: true, platform: 'node', format: 'cjs', target: 'node24', outfile: `${DIST}/fastpick.cjs`, logLevel: 'warning' });

// 2. The icon: an .ico holding the 256 px PNG logo as it is.
const png = fs.readFileSync('assets/logo.png');
const header = Buffer.alloc(22);
header.writeUInt16LE(1, 2); header.writeUInt16LE(1, 4); // icon, 1 image
header.writeUInt16LE(1, 10); header.writeUInt16LE(32, 12); // 256 x 256 (stored as 0), 1 plane, 32 bits
header.writeUInt32LE(png.length, 14); header.writeUInt32LE(22, 18);
fs.writeFileSync(`${DIST}/logo.ico`, Buffer.concat([header, png]));

// 3. A copy of node.exe without its signature (it no longer matches once changed) or console window, with
// FastPick's icon and name.
const base = `${DIST}/node-base.exe`;
const exe = fs.readFileSync(process.execPath);
const pe = exe.readUInt32LE(0x3c);
const security = pe + 24 + 144; // PE32+ optional header: data directory 4 (certificate table)
const certAt = exe.readUInt32LE(security);
const unsigned = certAt ? exe.subarray(0, certAt) : exe;
unsigned.writeUInt32LE(0, security); unsigned.writeUInt32LE(0, security + 4);
unsigned.writeUInt16LE(2, pe + 24 + 68); // Windows GUI subsystem: no console window (at login or when opened)
fs.writeFileSync(base, unsigned);
const version = `${pkg.version}.0`;
await rcedit(base, {
  icon: `${DIST}/logo.ico`, 'file-version': version, 'product-version': version,
  'version-string': { ProductName: 'FastPick', FileDescription: 'FastPick (Stremio add-on)', CompanyName: 'Coldobird', OriginalFilename: 'FastPick.exe', LegalCopyright: 'MIT license' },
});

// 4. The single executable.
fs.writeFileSync(`${DIST}/sea-config.json`, JSON.stringify({
  main: `${DIST}/fastpick.cjs`, output: `${DIST}/FastPick.exe`, executable: base,
  disableExperimentalSEAWarning: true, assets: { 'logo.png': 'assets/logo.png' },
}));
execFileSync(process.execPath, ['--build-sea', `${DIST}/sea-config.json`], { stdio: 'inherit' });
for (const f of ['fastpick.cjs', 'logo.ico', 'node-base.exe', 'sea-config.json']) fs.rmSync(`${DIST}/${f}`);
console.log(`${DIST}/FastPick.exe ${pkg.version} (${(fs.statSync(`${DIST}/FastPick.exe`).size / 1048576).toFixed(0)} MB)`);
