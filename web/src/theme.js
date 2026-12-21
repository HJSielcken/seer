// Theme choice: 'system', 'light' or 'dark', kept in localStorage.
//
// Dark Reader: our own dark theme carries <meta name="darkreader-lock">, the
// extension's opt-out for pages that are already dark, so it isn't darkened
// twice. With the choice on 'system', a page that Dark Reader is darkening
// switches to our dark theme. With 'light', Dark Reader may convert the page.
import { useEffect, useState } from 'preact/hooks';

const KEY = 'theme';
const root = document.documentElement;
const mq = matchMedia('(prefers-color-scheme: dark)');
const listeners = new Set();
let darkReader = false; // seen on this page; stays set, because the lock removes its markers

export const themeChoice = () => {
  const v = localStorage.getItem(KEY);
  return v === 'light' || v === 'dark' ? v : 'system';
};

const effective = () => {
  const c = themeChoice();
  if (c !== 'system') return c;
  return mq.matches || darkReader ? 'dark' : 'light';
};

function apply() {
  const t = effective();
  root.dataset.theme = t;
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', t === 'dark' ? '#0b0d12' : '#11141b');
  const lock = document.querySelector('meta[name="darkreader-lock"]');
  if (t === 'dark' && !lock) {
    const m = document.createElement('meta');
    m.name = 'darkreader-lock';
    document.head.append(m);
  } else if (t === 'light') lock?.remove();
  listeners.forEach((fn) => fn());
}

export function setTheme(choice) {
  // Dark Reader only comes back after a reload once a page has been locked.
  const unlock = darkReader && choice === 'light' && effective() === 'dark';
  if (choice === 'system') localStorage.removeItem(KEY);
  else localStorage.setItem(KEY, choice);
  if (unlock) location.reload();
  else apply();
}

function watchDarkReader() {
  const check = () => {
    if (darkReader || !root.hasAttribute('data-darkreader-scheme')) return;
    darkReader = true;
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
