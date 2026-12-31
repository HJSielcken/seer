import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { api, changes } from './api.js';

// The last answer per path. A page you return to starts with it and refreshes
// behind it, so it doesn't build up from nothing each time.
const cache = new Map();
export const cached = (path) => cache.get(path);
export const keep = (path, data) => cache.set(path, data);
const cleared = [];
export const onClear = (fn) => cleared.push(fn);
export const clearCache = () => { changes.count++; cache.clear(); cleared.forEach((fn) => fn()); };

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

// useMedia follows a media query.
function useMedia(mq) {
  const [is, set] = useState(mq.matches);
  useEffect(() => {
    const on = () => set(mq.matches);
    on();
    mq.addEventListener('change', on);
    return () => mq.removeEventListener('change', on);
  }, [mq]);
  return is;
}

// Keep these widths the same as in style.css.
const wide = matchMedia('(min-width: 1680px)');
const list = matchMedia('(max-width: 1000px)');
export const phone = matchMedia('(max-width: 760px)');

// useWide is true where a page has room for a column on the right.
export const useWide = () => useMedia(wide);

// useList is true where the calendar is a list of days instead of a grid.
export const useList = () => useMedia(list);

// useColumns is how many cards fit beside each other in Coming up on Home: four
// on a computer, more on a wider window, and 0 where the page is a list.
const columnsNow = () => (list.matches ? 0 : Math.max(4, Math.floor((innerWidth - 310) / 440)));
export function useColumns() {
  const [n, set] = useState(columnsNow);
  useEffect(() => {
    const on = () => set(columnsNow());
    on();
    addEventListener('resize', on);
    return () => removeEventListener('resize', on);
  }, []);
  return n;
}

// usePhone is true where the pages are in a bar at the bottom.
export const usePhone = () => useMedia(phone);

// usePatience turns true after ms: long enough waited for a page to be complete.
export function usePatience(ms = 1200) {
  const [over, setOver] = useState(false);
  useEffect(() => { const t = setTimeout(() => setOver(true), ms); return () => clearTimeout(t); }, []);
  return over;
}

const pathOf = (route) => route.split('?')[0];

// useParam keeps a filter in the address, so Back, a reload and a shared link
// return to it. Each choice is a step for Back; with replace (for typing) it
// is not.
export function useParam(name, fallback = '', { replace = false } = {}) {
  const [, redraw] = useState(0);
  const [path, query] = location.hash.split('?');
  const params = new URLSearchParams(query);
  const value = params.get(name) ?? fallback;
  const set = (v) => {
    const now = new URLSearchParams(location.hash.split('?')[1]);
    if (v === fallback) now.delete(name); else now.set(name, v);
    const hash = `${path || '#/'}${now.toString() && `?${now}`}`;
    if (hash === location.hash) return;
    if (replace) { history.replaceState(history.state, '', hash); redraw((n) => n + 1); } else location.hash = hash;
  };
  return [value, set];
}

// useRoute follows the address. A new page starts at the top; Back and Forward
// return to where you were on that page. With the route come the one before it
// (from) and, on the page of a title or a person, the last page that was not
// one (root).
export const isTitle = (route) => /^\/(media|tmdb|person)\//.test(route);
const scrolls = new Map(); // of each step: how far down its page was, and how far each of its rows sideways
let landed = {}; // the rows of the page you came back to
let place = 0; // how far down that page was
let entries = 0;

// useRow keeps how far a row that scrolls sideways was, for when you come back
// to its page. The name says which row of the page it is. A row can appear
// later than its page, so it looks for its place by itself.
export function useRow(name) {
  const row = useRef();
  useLayoutEffect(() => {
    if (!row.current) return;
    row.current.dataset.row = name;
    if (landed[name]) row.current.scrollLeft = landed[name];
  }, []);
  return row;
}

// useLanding goes to where you were on a page that is short until it has loaded.
// It never goes back up, in case you scrolled down meanwhile.
export function useLanding(ready) {
  const short = useRef(!ready);
  useLayoutEffect(() => {
    if (!ready || !short.current) return;
    short.current = false;
    if (place > scrollY) window.scrollTo(0, place);
  }, [ready]);
}

const rowsNow = () => Object.fromEntries([...document.querySelectorAll('[data-row]')].map((el) => [el.dataset.row, el.scrollLeft]));

export function useRoute() {
  const get = () => {
    // Downloads was called Activity, and links to it may still say so.
    if (/^#\/activity\b/.test(location.hash)) history.replaceState(history.state, '', location.hash.replace('activity', 'downloads'));
    return location.hash.replace(/^#/, '') || '/';
  };
  const [at, setAt] = useState({ route: get(), top: null });
  const { from, root } = history.state || {};
  useEffect(() => {
    history.scrollRestoration = 'manual';
    const mark = (from, root) => { const key = `${Date.now()}-${entries++}`; history.replaceState({ key, from, root }, ''); return key; };
    let key = history.state?.key || mark();
    let last = { route: get(), root: history.state?.root };
    const on = () => {
      scrolls.set(key, { top: scrollY, rows: rowsNow() }); // the page you leave is still there
      const back = history.state?.key;
      const route = get();
      key = back || mark(last.route, isTitle(last.route) ? last.root : last.route);
      last = { route, root: history.state?.root };
      landed = scrolls.get(back)?.rows || {};
      place = scrolls.get(back)?.top || 0;
      // Another filter of the same page leaves you where you are.
      setAt((old) => ({ route, top: back ? scrolls.get(back)?.top || 0 : pathOf(route) === pathOf(old.route) ? null : 0 }));
    };
    addEventListener('hashchange', on);
    return () => removeEventListener('hashchange', on);
  }, []);
  useLayoutEffect(() => { if (at.top != null) window.scrollTo(0, at.top); }, [at]);
  return { route: at.route, from, root };
}

// useParams is useParam for a page that changes several at once: one step for
// Back. An empty value leaves the address.
export function useParams() {
  const [path, query] = location.hash.split('?');
  const params = new URLSearchParams(query);
  const change = (values) => {
    const now = new URLSearchParams(location.hash.split('?')[1]);
    Object.entries(values).forEach(([k, v]) => (v ? now.set(k, v) : now.delete(k)));
    const hash = `${path || '#/'}${now.toString() && `?${now}`}`;
    if (hash !== location.hash) location.hash = hash;
  };
  return [(name) => params.get(name) || '', change];
}

// useSearch follows a search that answers in parts: with every site that is
// done, the results so far. Without a path it does nothing.
export function useSearch(path) {
  const [state, set] = useState({ loading: true });
  useEffect(() => {
    if (!path) { set({}); return; }
    const stop = new AbortController();
    set({ loading: true });
    let last;
    api.stream(path, (data) => set({ data: last = data }), stop.signal)
      .catch((error) => error)
      .then((error) => {
        if (stop.signal.aborted || (!error && last && !last.waiting.length)) return;
        set({ data: last, error: last || !error ? 'The connection was lost before every site had answered.' : error });
      });
    return () => stop.abort();
  }, [path]);
  return state;
}
