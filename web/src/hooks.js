import { useEffect, useState, useCallback } from 'preact/hooks';
import { api } from './api.js';

// useFetch loads path and optionally refreshes every `every` ms.
export function useFetch(path, every = 0) {
  const [state, set] = useState({ data: null, error: null, loading: true });
  const load = useCallback(() => {
    if (!path) return Promise.resolve();
    return api.get(path).then(
      (data) => set({ data, error: null, loading: false }),
      (error) => set((s) => ({ data: s.data, error, loading: false })),
    );
  }, [path]);
  useEffect(() => {
    set({ data: null, error: null, loading: true });
    load();
    if (!every) return;
    const t = setInterval(load, every);
    return () => clearInterval(t);
  }, [load, every]);
  return { ...state, reload: load };
}

export function useRoute() {
  const get = () => location.hash.replace(/^#/, '') || '/';
  const [route, setRoute] = useState(get());
  useEffect(() => {
    const on = () => { setRoute(get()); window.scrollTo(0, 0); };
    addEventListener('hashchange', on);
    return () => removeEventListener('hashchange', on);
  }, []);
  return route;
}
