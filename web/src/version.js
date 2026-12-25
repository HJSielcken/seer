// Whether the server has another version of the web app than this page.
import { api } from './api.js';
import { ask } from './dialog.jsx';
import { fill, strings } from './strings.js';

const MINUTE = 60000, DAY = 24 * 60 * MINUTE;

// askForUpdates looks for a new version every minute while seer is open, and asks
// to load it. It waits for a moment that nothing plays and no dialog is open. After
// a no it asks again for the next version, or a day later: a TV keeps seer open for weeks.
export function askForUpdates() {
  let looking = false, found = '', foundAt = 0, declined = '', declinedAt = 0;
  const look = async () => {
    if (looking || document.hidden) return;
    looking = true;
    try {
      if (Date.now() - foundAt >= MINUTE) { found = await newVersion(); foundAt = Date.now(); }
      const no = found === declined && Date.now() - declinedAt < DAY;
      if (found && !no && idle() && document.querySelector('.shell')) { // not in the player, or while signing in
        if (await wanted()) location.reload();
        else { declined = found; declinedAt = Date.now(); }
      }
    } catch { /* the server is away, or the network of a TV that just woke up: soon again */ } finally { looking = false; }
  };
  setInterval(look, 15000);
  document.addEventListener('visibilitychange', look);
}

// wanted asks whether to load the new version, and shows what is new in it.
async function wanted() {
  const w = strings.update;
  const { current, releases } = await Promise.race([api.get('/update'), new Promise((r) => setTimeout(r, 5000, {}))]).catch(() => ({}));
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

// newVersion is the script of the version on the server, or '' when it is this one.
// A request that was under way when a TV went to standby may never get an answer.
export async function newVersion() {
  const res = await fetch('/', { cache: 'no-store', signal: AbortSignal.timeout(10000) });
  if (!res.ok || res.redirected) return '';
  const theirs = script(new DOMParser().parseFromString(await res.text(), 'text/html'));
  return theirs && theirs !== script(document) ? theirs : '';
}

// idle: a reload loses nothing. Dialogs and forms may hold something typed.
export const idle = () => !document.querySelector('dialog[open]') && !document.activeElement?.matches('input, textarea, select') && !/^#\/(settings|profile|users\/)/.test(location.hash);
