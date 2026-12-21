import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { api } from './api.js';

// The last answer per path. A page you return to starts with it and refreshes
// behind it, so it doesn't build up from nothing each time.
const cache = new Map();
export const clearCache = () => cache.clear();

// useFetch loads path and optionally refreshes every `every` ms.
//   keep   show the previous answer while another path loads (filters, weeks)
//   fresh  never start from an earlier answer (forms you edit, live searches)
export function useFetch(path, every = 0, { keep = false, fresh = false } = {}) {
  const initial = (old = null) => {
    const hit = fresh ? undefined : cache.get(path);
    return { data: hit ?? old, error: null, loading: hit === undefined };
  };
  const [state, set] = useState(() => initial());
  const current = useRef(path);
  const load = useCallback(() => {
    if (!path) return Promise.resolve();
    return api.get(path).then(
      (data) => {
        if (!fresh) cache.set(path, data);
        if (current.current === path) set({ data, error: null, loading: false });
      },
      (error) => { if (current.current === path) set((s) => ({ data: s.data, error, loading: false })); },
    );
  }, [path]);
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
