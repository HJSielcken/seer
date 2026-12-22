import { useState } from 'preact/hooks';
import { useFetch, useParam } from './hooks.js';
import { Badge, Card, Counts, Error, isLeftAlone, Seg, Skeleton, Thumb, typeName } from './components.jsx';
import { day } from './format.js';

const is = {
  all: () => true,
  movie: (m) => m.type === 'movie',
  tv: (m) => m.type === 'tv',
  wanted: (m) => m.status === 'wanted' || m.status === 'partial',
  downloading: (m) => m.status === 'downloading',
};

export function Library() {
  const { data, error } = useFetch('/library', 15000);
  const [chosen, setFilter] = useParam('show', 'all');
  const filter = is[chosen] ? chosen : 'all';
  const [view, setView] = useState(localStorage.getItem('libraryView') || 'grid');
  const [q, setQ] = useParam('q', '', { replace: true });
  const pickView = (v) => { setView(v); localStorage.setItem('libraryView', v); };
  const n = (k) => data?.filter(is[k]).length;
  const items = (data || []).filter((m) => is[filter](m) && (!q || m.title.toLowerCase().includes(q.toLowerCase())));
  return (
    <section class="full">
      <div class="page-head">
        <h1>Library</h1>
        <Seg label="View" value={view} onChange={pickView} options={[['grid', 'Posters', 'grid'], ['list', 'List', 'list']]} />
      </div>
      <Counts label="Filter" value={filter} onChange={setFilter} options={[
        ['all', 'All', n('all')], ['movie', 'Movies', n('movie')], ['tv', 'Series', n('tv')],
        ['wanted', 'Missing', n('wanted')], ['downloading', 'Downloading', n('downloading')]]} />
      <input class="search" type="search" aria-label="Filter library" placeholder="Filter library" value={q} onInput={(e) => setQ(e.currentTarget.value)} />
      <Error error={error} />
      {!data && !error && <Skeleton kind={view === 'grid' ? 'grid' : 'rows'} n={18} />}
      {view === 'grid' ? (
        <div class="grid">
          {items.map((m) => (
            <Card key={m.id} href={`#/media/${m.id}`} poster={m.posterPath} title={m.title} year={m.year} type={m.type} status={m.status} />
          ))}
        </div>
      ) : items.length > 0 && (
        <div class="table-wrap">
          <table class="list">
            <thead><tr><th><span class="sr">Poster</span></th><th>Title</th><th>Type</th><th>Episodes</th><th>Added</th><th>Status</th><th>Links</th></tr></thead>
            <tbody>
              {items.map((m) => (
                <tr key={m.id}>
                  <td><Thumb path={m.posterPath} /></td>
                  <td class="cell-title"><a href={`#/media/${m.id}`}><strong>{m.title}</strong></a> <span class="muted">{m.year || ''}</span></td>
                  <td data-label="Type">{typeName(m.type)}</td>
                  <td data-label="Episodes">{m.type !== 'tv' ? '' : m.episodeCount ? `${m.episodeFiles} of ${m.episodeCount}` : 'None yet'}</td>
                  <td data-label="Added" class="nowrap">{day(m.addedAt)}</td>
                  <td><Badge status={m.status} />{isLeftAlone(m) && <span class="muted small"> Not monitored</span>}</td>
                  <td class="cell-links">
                    {m.links?.jellyfin && <a href={m.links.jellyfin} target="_blank" rel="noreferrer">Jellyfin</a>}
                    {m.links?.tmdb && <a href={m.links.tmdb} target="_blank" rel="noreferrer">TMDB</a>}
                    {m.links?.imdb && <a href={m.links.imdb} target="_blank" rel="noreferrer">IMDb</a>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {data && !items.length && <p class="muted">{data.length ? 'Nothing matches this filter.' : <>Nothing here yet. <a href="#/search">Find something to request.</a></>}</p>}
    </section>
  );
}
