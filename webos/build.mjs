// Makes the package of the app for LG TVs: node webos/build.mjs [version], after
// npm ci in web/. It comes in out/.
import { execFileSync } from 'node:child_process';
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const here = import.meta.dirname, root = join(here, '..');
const version = process.argv[2] || '0.0.1';
if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error(`The version has to look like 0.2.0, not ${version}`);
const strings = JSON.parse(readFileSync(join(root, 'core/strings/en.json'), 'utf8'));

const app = mkdtempSync(join(tmpdir(), 'seer-webos-'));
try {
  for (const file of ['main.js', 'icon.png', 'largeIcon.png', 'splash.png']) cpSync(join(here, file), join(app, file));
  cpSync(join(root, 'web/node_modules/@fontsource/barlow-condensed/files/barlow-condensed-latin-800-normal.woff2'), join(app, 'barlow.woff2'));
  const page = readFileSync(join(here, 'index.html'), 'utf8').replace(/\{\{(\w+)\.(\w+)\}\}/g, (_, group, key) => {
    const text = strings[group]?.[key];
    if (!text) throw new Error(`${group}.${key} is not in en.json`);
    return text.replaceAll('&', '&amp;').replaceAll('"', '&quot;').replaceAll('<', '&lt;');
  });
  writeFileSync(join(app, 'index.html'), page);
  writeFileSync(join(app, 'appinfo.json'), JSON.stringify({ ...JSON.parse(readFileSync(join(here, 'appinfo.json'), 'utf8')), version }, null, 2));
  mkdirSync(join(root, 'out'), { recursive: true });
  // LG's own tool. It warns that requiredACG is missing. That stays so: with it a TV
  // on webOS 26 refuses every call it doesn't list, and LG's list doesn't have the one
  // webos.js asks for HDR with. Only LG's store needs it.
  execFileSync('npx', ['--yes', '--package=@webos-tools/cli@3.2.6', 'ares-package', '--no-minify', app, '--outdir', join(root, 'out')], { stdio: 'inherit' });
} finally {
  rmSync(app, { recursive: true, force: true });
}
