import { useEffect, useRef, useState } from 'preact/hooks';
import { img } from './api.js';
import { useFetch, useParam } from './hooks.js';
import { Badge, Error, Filters, HitCard, Skeleton, Spinner, Thumb, recommendedTitle, typeName } from './components.jsx';
import { Icon } from './icons.jsx';
import { inLibrary } from './format.js';

const recent = () => { try { return JSON.parse(localStorage.getItem('recentSearches')) || []; } catch { return []; } };
const remember = (q) => localStorage.setItem('recentSearches', JSON.stringify([q, ...recent().filter((x) => x !== q)].slice(0, 8)));

// Recommended is what to request when you have nothing in mind.
function Recommended({ type }) {
  const { data, error } = useFetch(`/discover/recommended?type=${type}`, 0, { keep: true });
  if (data && !data.results.length) return null;
  return (
    <div class="recommended">
      <div class="section-head"><h2>{data ? recommendedTitle(data) : <>&nbsp;</>}</h2></div>
      <Error error={error} />
      {!data && !error && <Skeleton kind="grid" n={12} />}
      {data && <div class="grid">{data.results.map((r) => <HitCard key={r.type + r.tmdbId} r={r} showType={!type} />)}</div>}
    </div>
  );
}

// Every link to this page puts the cursor in its field, also when you are on
// the page already. What was there is selected, so typing replaces it.
let tapped = false;
addEventListener('click', (e) => {
  if (!e.target.closest?.('a[href="#/search"]')) return;
  tapped = true;
  dispatchEvent(new Event('search-tapped'));
});

// libraryFirst puts what you have above the rest of the results. Titles from
// the library don't wait for TMDB.
export function libraryFirst(library, term, found) {
  const key = (r) => r.type + r.tmdbId;
  const status = new Map(library.map((m) => [key(m), m.status]));
  const mine = inLibrary(library, term.toLowerCase()).slice(0, 10).map((m) => ({ ...m, voteAverage: m.rating }));
  const shown = new Set(mine.map(key));
  const rest = found.filter((r) => !shown.has(key(r)));
  // TMDB also knows other names of what you have.
  return [...mine, ...rest.filter((r) => status.has(key(r))), ...rest.filter((r) => !status.has(key(r)))];
}

export function Search({ route, initial }) {
  const [q, setQ] = useState(initial ?? sessionStorage.getItem('q') ?? '');
  const [term, setTerm] = useState(q.trim());
  const [type, setType] = useParam('type');
  const [sel, setSel] = useState(0);
  const [, setParam] = useParam('q', '', { replace: true });
  const [, setClears] = useState(0);
  const field = useRef();
  const list = useRef();
  useEffect(() => {
    const t = setTimeout(() => {
      const v = q.trim();
      setTerm(v);
      setSel(0);
      sessionStorage.setItem('q', q);
      // Keep the address in step, so Back and a reload return to these results.
      setParam(v);
    }, 350);
    return () => clearTimeout(t);
  }, [q]);
  // Back, or a search from elsewhere, brings its own words.
  useEffect(() => {
    if (initial == null) { setParam(q.trim()); return; }
    if (initial === q.trim()) return;
    setQ(initial);
    setTerm(initial);
    setSel(0);
  }, [route]);
  // On a phone only when you tapped Search: coming back to results, the
  // keyboard would cover them.
  useEffect(() => {
    if (tapped || matchMedia('(pointer: fine)').matches) { field.current.focus(); field.current.select(); }
    tapped = false;
    const on = () => { field.current.focus(); field.current.select(); tapped = false; };
    addEventListener('search-tapped', on);
    return () => removeEventListener('search-tapped', on);
  }, []);

  const { data, error, loading } = useFetch(term ? `/discover/search?type=${type}&q=${encodeURIComponent(term)}` : null, 0, { keep: true });
  const { data: library } = useFetch('/library', 60000);
  const results = libraryFirst((library || []).filter((m) => !type || m.type === type), term, data?.results || []);
  const cur = results[Math.min(sel, results.length - 1)];
  const open = (r) => { remember(term); location.hash = `#/tmdb/${r.type}/${r.tmdbId}`; };
  const onKey = (e) => {
    if (!results.length) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const n = Math.max(0, Math.min(results.length - 1, sel + (e.key === 'ArrowDown' ? 1 : -1)));
      setSel(n);
      list.current?.children[n]?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Enter' && cur && !loading && term === q.trim()) open(cur);
  };

  const searches = recent();
  const clearRecent = () => { localStorage.removeItem('recentSearches'); setClears((n) => n + 1); field.current.focus(); };
  return (
    <section class="search-page full">
      <h1>Search</h1>
      <div class="bigfield">
        <Icon name="search" size={36} width={2.4} />
        <input ref={field} type="search" aria-label="Search movies and series" placeholder="Movie or series" value={q}
          onInput={(e) => setQ(e.currentTarget.value)} onKeyDown={onKey} autocomplete="off" spellcheck={false} />
        {q && <button class="icon plain" aria-label="Clear search" onClick={() => { setQ(''); field.current.focus(); }}><Icon name="x" size={24} /></button>}
      </div>
      <div class="toolbar">
        <Filters bare label="Type" value={type} onChange={(t) => { setParam(q.trim()); setType(t); setSel(0); }} options={[['', 'Everything'], ['movie', 'Movies'], ['tv', 'Series']]} />
        <span class="muted small keys-hint">Arrow keys move, Enter opens</span>
      </div>
      <Error error={error} />
      {!term && (
        <div class="recent">
          {searches.length > 0 ? (
            <>
              <div class="section-head">
                <h2>Recent searches</h2>
                <button class="plain" aria-label="Clear recent searches" onClick={clearRecent}>Clear</button>
              </div>
              {searches.map((r) => <button key={r} class="line" onClick={() => setQ(r)}>{r}<Icon name="up" /></button>)}
            </>
          ) : <p class="muted">Type a title to find something to request, or something you already have.</p>}
        </div>
      )}
      {!term && <Recommended type={type} />}
      {term && loading && !results.length && <Spinner />}
      {term && data && !loading && !results.length && <p class="muted">Nothing found for “{term}”.</p>}
      {results.length > 0 && (
        <div class="split">
          <div class="results" ref={list}>
            {results.map((r, i) => (
              <a key={r.type + r.tmdbId} class={`result ${i === sel ? 'on' : ''}`} href={`#/tmdb/${r.type}/${r.tmdbId}`}
                onMouseEnter={() => setSel(i)} onFocus={() => setSel(i)} onClick={() => remember(term)}>
                <Thumb path={r.posterPath} />
                <span class="grow"><strong>{r.title}</strong>
                  <span class="muted small">{[typeName(r.type), r.year, r.voteAverage ? `★ ${r.voteAverage.toFixed(1)}` : null].filter(Boolean).join(' · ')}</span></span>
                {r.status ? <Badge status={r.status} /> : <span class="muted small">Not requested</span>}
              </a>
            ))}
          </div>
          {cur && (
            <aside class="preview" aria-label={cur.title}>
              {(cur.backdropPath || cur.posterPath) && <img src={img(cur.backdropPath || cur.posterPath, 'w780')} alt="" />}
              <div>
                <h2>{cur.title}</h2>
                <p class="facts">{[cur.year, typeName(cur.type), cur.voteAverage ? `★ ${cur.voteAverage.toFixed(1)} on TMDB` : null].filter(Boolean).map((f) => <span key={f}>{f}</span>)}</p>
                <Badge status={cur.status} />
                <p>{cur.overview || 'No description yet.'}</p>
                <div class="actions">
                  <a class="button primary" href={`#/tmdb/${cur.type}/${cur.tmdbId}`} onClick={() => remember(term)}>{cur.status && cur.status !== 'declined' ? 'Details' : 'Details and request'}</a>
                </div>
              </div>
            </aside>
          )}
        </div>
      )}
    </section>
  );
}
