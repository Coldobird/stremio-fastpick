// Every module loads (catches errors in code the behaviour tests do not reach, e.g. the monitors).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const LIB = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'lib');

for (const file of fs.readdirSync(LIB).filter((f) => f.endsWith('.mjs'))) {
  test(`lib/${file} loads`, async () => {
    const mod = await import(pathToFileURL(path.join(LIB, file)).href);
    assert.ok(Object.keys(mod).length > 0);
  });
}
