// FastPick: local Stremio addon that wraps Torrentio, measures the real download speed of the candidates through
// Stremio's own streaming server, and lists first the best quality that will not buffer.
// Run from source (`npm start`); FastPick.exe starts the same thing from its install folder.
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { startFastPick } from './lib/main.mjs';

const DIR = path.dirname(fileURLToPath(import.meta.url));
startFastPick(DIR, path.join(DIR, 'assets', 'logo.png')).then((port) => console.log(`FastPick on http://127.0.0.1:${port}/manifest.json`));
