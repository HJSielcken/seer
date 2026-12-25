// Whether the server has another version of the web app than this page.
import { ask } from './dialog.jsx';
import { strings } from './strings.js';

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
        const w = strings.update;
        if (await ask({ title: w.web, text: w.webText, options: [{ label: w.webNow, value: true, kind: 'primary' }] })) location.reload();
      }
    } catch { /* the server is away: later again */ } finally { looking = false; }
  };
  setInterval(() => found && look(), 15000);
  setInterval(look, 10 * 60000);
  document.addEventListener('visibilitychange', look);
}

const script = (doc) => doc.querySelector('script[type=module][src]')?.getAttribute('src');

export async function newVersion() {
  const res = await fetch('/', { cache: 'no-store' });
  if (!res.ok || res.redirected) return false;
  const theirs = script(new DOMParser().parseFromString(await res.text(), 'text/html'));
  return !!theirs && theirs !== script(document);
}

// idle: a reload loses nothing. Dialogs and forms may hold something typed.
export const idle = () => !document.querySelector('dialog[open]') && !document.activeElement?.matches('input, textarea, select') && !/^#\/(settings|profile|users\/)/.test(location.hash);
