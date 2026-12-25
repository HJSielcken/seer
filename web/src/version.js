// Whether the server has another version of the web app than this page.
import { api } from './api.js';
import { ask } from './dialog.jsx';
import { fill, strings } from './strings.js';

// askForUpdates looks for a new version while seer is open, and asks once to load
// it. It waits for a moment that nothing plays and no dialog is open.
export function askForUpdates() {
  let looking = false, found = false, asked = false;
  const look = async () => {
    if (looking || asked || document.hidden) return;
    looking = true;
    try {
      found ||= await newVersion();
      if (found && idle() && document.querySelector('.shell')) { // not in the player, or while signing in
        asked = true;
        if (await wanted()) location.reload();
      }
    } catch { /* the server is away: later again */ } finally { looking = false; }
  };
  setInterval(() => found && look(), 15000);
  setInterval(look, 10 * 60000);
  document.addEventListener('visibilitychange', look);
}

// wanted asks whether to load the new version, and shows what is new in it.
async function wanted() {
  const w = strings.update;
  const { current, releases } = await api.get('/update').catch(() => ({}));
  const released = isRelease(current);
  const changes = newSince(import.meta.env.VITE_VERSION, releases);
  const now = { label: w.webNow, value: 'now', kind: 'primary' };
  const answer = await ask({
    title: released ? fill(w.webTo, { version: current }) : w.web, text: w.webText,
    options: changes.length ? [now, { label: w.whatsNew, value: 'changes' }] : [now],
  });
  return answer === 'now' || (answer === 'changes' && await ask({ title: fill(w.newIn, { version: current }), list: changes, options: [now] }) === 'now');
}

const numbers = (v) => v.split('.').map(Number);
const isRelease = (v) => /^\d+\.\d+\.\d+$/.test(v || '');
const isNewer = (a, b) => { const i = a.findIndex((n, k) => n !== b[k]); return i >= 0 && a[i] > b[i]; };

// newSince lists the changes after the version of this page, the newest first. A
// page that is no release only gets those of the last one.
const newSince = (mine, releases = []) => (isRelease(mine) ? releases.filter((r) => isNewer(numbers(r.version), numbers(mine))) : releases.slice(0, 1)).flatMap((r) => r.changes);

const script = (doc) => doc.querySelector('script[type=module][src]')?.getAttribute('src');

export async function newVersion() {
  const res = await fetch('/', { cache: 'no-store' });
  if (!res.ok || res.redirected) return false;
  const theirs = script(new DOMParser().parseFromString(await res.text(), 'text/html'));
  return !!theirs && theirs !== script(document);
}

// idle: a reload loses nothing. Dialogs and forms may hold something typed.
export const idle = () => !document.querySelector('dialog[open]') && !document.activeElement?.matches('input, textarea, select') && !/^#\/(settings|profile|users\/)/.test(location.hash);
