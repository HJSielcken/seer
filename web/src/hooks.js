import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { api, changes } from './api.js';

// The last answer per path. A page you return to starts with it and refreshes
// behind it, so it doesn't build up from nothing each time.
const cache = new Map();
export const clearCache = () => { changes.count++; cache.clear(); };

// Everything on screen is loaded again after you change something, wherever
// the button was, and when you come back to the tab.
const shown = new Set();
let soon;
changes.listeners.add(() => {
  clearTimeout(soon);
  soon = setTimeout(() => shown.forEach((refresh) => refresh(false)), 30);
});
document.addEventListener('visibilitychange', () => {
  if (!document.hidden) shown.forEach((refresh) => refresh(true));
});

// useRefresh runs fn at those moments.
export function useRefresh(fn) {
  const latest = useRef(fn);
  latest.current = fn;
  useEffect(() => {
    const refresh = (returned) => latest.current(returned);
    shown.add(refresh);
    return () => shown.delete(refresh);
  }, []);
}

// useFetch loads path and optionally refreshes every `every` ms.
//   keep   show the previous answer while another path loads (filters, weeks)
//   fresh  never start from an earlier answer, and only load again when asked
//          (forms you edit, live searches)
export function useFetch(path, every = 0, { keep = false, fresh = false } = {}) {
  const initial = (old = null) => {
    const hit = fresh ? undefined : cache.get(path);
    return { data: hit ?? old, error: null, loading: hit === undefined };
  };
  const [state, set] = useState(() => initial());
  const current = useRef(path);
  // Answers can overtake each other: only one newer than what is shown counts.
  const asked = useRef({ n: 0, shown: 0, change: 0 });
  const load = useCallback(() => {
    if (!path) return Promise.resolve();
    const n = ++asked.current.n;
    const change = asked.current.change = changes.count;
    const outdated = () => current.current !== path || n < asked.current.shown || (!fresh && change !== changes.count);
    return api.get(path).then(
      (data) => {
        if (outdated()) return;
        asked.current.shown = n;
        if (!fresh) cache.set(path, data);
        set({ data, error: null, loading: false });
      },
      (error) => {
        if (outdated()) return;
        asked.current.shown = n;
        set((s) => ({ data: s.data, error, loading: false }));
      },
    );
  }, [path]);
  useRefresh((returned) => {
    if (!fresh && (returned || asked.current.change !== changes.count)) load();
  });
  useEffect(() => {
    if (current.current !== path) {
      current.current = path;
      set((s) => initial(keep && path ? s.data : null));
    }
    load();
    if (!every) return;
    const t = setInterval(load, every);
    return () => clearInterval(t);
  }, [load, every]);
  return { ...state, reload: load };
}

// usePatience turns true after ms: long enough waited for a page to be complete.
export function usePatience(ms = 1200) {
  const [over, setOver] = useState(false);
  useEffect(() => { const t = setTimeout(() => setOver(true), ms); return () => clearTimeout(t); }, []);
  return over;
}

// useRoute follows the address. A new page starts at the top; Back and Forward
// return to where you were on that page.
const scrolls = new Map();
let entries = 0;

export function useRoute() {
  const get = () => location.hash.replace(/^#/, '') || '/';
  const [at, setAt] = useState({ route: get(), top: null });
  useEffect(() => {
    history.scrollRestoration = 'manual';
    const mark = () => { const key = `${Date.now()}-${entries++}`; history.replaceState({ key }, ''); return key; };
    let key = history.state?.key || mark();
    const on = () => {
      scrolls.set(key, scrollY);
      const back = history.state?.key;
      key = back || mark();
      setAt({ route: get(), top: (back && scrolls.get(back)) || 0 });
    };
    addEventListener('hashchange', on);
    return () => removeEventListener('hashchange', on);
  }, []);
  useLayoutEffect(() => { if (at.top != null) window.scrollTo(0, at.top); }, [at]);
  return at.route;
}
