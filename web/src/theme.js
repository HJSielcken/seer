// Theme choice: 'system', 'light' or 'dark', kept in localStorage.
//
// Dark Reader: <meta name="darkreader-lock"> asks the extension to leave the
// page alone. Our dark theme has it, and the light one when you picked it: then
// light is what you want. With the choice on 'system', a page that Dark Reader
// is darkening switches to our dark theme.
import { useEffect, useState } from 'preact/hooks';
import { onTV } from './webos.js';

const KEY = 'theme';
const root = document.documentElement;
const mq = matchMedia('(prefers-color-scheme: dark)');
const listeners = new Set();
// What Dark Reader was doing on this page: 'dark' or 'dimmed' (its light mode).
// Stays set, because the lock removes its markers.
let darkReader = '';

export const themeChoice = () => {
  const v = localStorage.getItem(KEY);
  return v === 'light' || v === 'dark' ? v : 'system';
};

const effective = () => {
  const c = themeChoice();
  if (c !== 'system') return c;
  if (onTV) return 'dark'; // a TV doesn't say, and a white one lights up the room
  return mq.matches || darkReader === 'dark' ? 'dark' : 'light';
};

function apply() {
  const t = effective();
  root.dataset.theme = t;
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', t === 'dark' ? '#0b0d12' : '#11141b');
  const lock = document.querySelector('meta[name="darkreader-lock"]');
  const wanted = t === 'dark' || themeChoice() === 'light' || darkReader;
  if (wanted && !lock) {
    const m = document.createElement('meta');
    m.name = 'darkreader-lock';
    document.head.append(m);
  } else if (!wanted) lock?.remove();
  listeners.forEach((fn) => fn());
}

export function setTheme(choice) {
  if (choice === 'system') localStorage.removeItem(KEY);
  else localStorage.setItem(KEY, choice);
  apply();
}

function watchDarkReader() {
  const check = () => {
    if (darkReader || !root.hasAttribute('data-darkreader-scheme')) return;
    darkReader = root.getAttribute('data-darkreader-scheme');
    apply();
  };
  check();
  new MutationObserver(check).observe(root, { attributes: true, attributeFilter: ['data-darkreader-scheme'] });
}

export function initTheme() {
  mq.addEventListener('change', apply);
  addEventListener('storage', (e) => { if (e.key === KEY) apply(); });
  watchDarkReader();
  apply();
}

export function useTheme() {
  const [, tick] = useState(0);
  useEffect(() => {
    const fn = () => tick((n) => n + 1);
    listeners.add(fn);
    return () => listeners.delete(fn);
  }, []);
  return { choice: themeChoice(), effective: effective() };
}
