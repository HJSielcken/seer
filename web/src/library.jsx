import { useState } from 'preact/hooks';
import { bytes, can } from './api.js';
import { useFetch, useParam, useParams } from './hooks.js';
import { Badge, Card, Error, isLeftAlone, Rating, SearchField, Seg, Skeleton, Switch, Thumb, typeName } from './components.jsx';
import { Modal } from './dialog.jsx';
import { BulkBar } from './library-bulk.jsx';
import { day, plural } from './format.js';
import { strings } from './strings.js';

const w = strings.library;

const statuses = {
  missing: ['Not found yet', (m) => ['wanted', 'notfound', 'space'].includes(m.status) || (m.status === 'partial' && m.monitored)],
  waiting: ['Waiting for release', (m) => m.status === 'waiting'],
  downloading: ['Downloading', (m) => m.status === 'downloading'],
  ready: ['Ready', (m) => m.status === 'available'],
  partial: ['Not complete', (m) => m.status === 'partial'],
  off: ['Not downloaded', (m) => m.status === 'unmonitored'],
};

const byTitle = (a, b) => a.title.localeCompare(b.title);
const sorts = {
  added: [w.newest, () => 0], // the order it comes in
  title: ['Title', byTitle],
  year: ['Year', (a, b) => b.year - a.year || byTitle(a, b)],
  rating: ['Rating', (a, b) => b.rating - a.rating || byTitle(a, b)],
  size: [w.bySize, (a, b) => b.size - a.size || byTitle(a, b)],
};

// A series counts as soon as one of its episodes is there.
const isPlayable = (m) => m.hasFile || m.episodeFiles > 0;

// Only titles with something to play are shown, unless ?show=all or a status
// is asked for: a status is about what isn't there yet.
const onlyPlayable = (f) => !f.show && !f.status;

// The filters as they are in the address; '' is no filter.
const names = ['type', 'status', 'genre', 'from', 'to', 'monitor', 'subtitles'];
const none = Object.fromEntries(names.map((k) => [k, '']));

const matches = (f, words) => (m) => (!onlyPlayable(f) || isPlayable(m))
  && (!f.type || m.type === f.type)
  && (!f.status || statuses[f.status][1](m))
  && (!f.genre || m.genres?.includes(f.genre))
  && (!f.from || m.year >= Number(f.from))
  && (!f.to || (m.year > 0 && m.year <= Number(f.to)))
  && (!f.monitor || !m.monitored)
  && (!f.subtitles || m.missingSubtitles)
  && (!words || `${m.title}\n${m.originalTitle}`.toLowerCase().includes(words));

const describe = (f) => [
  f.type && (f.type === 'tv' ? 'Series' : 'Movies'),
  f.status && statuses[f.status][0],
  f.genre,
  f.from && f.to ? (f.from === f.to ? f.from : `${f.from} to ${f.to}`) : f.from ? `From ${f.from}` : f.to ? `Until ${f.to}` : '',
  f.monitor && 'Auto-download off',
  f.subtitles && 'Missing subtitles',
].filter(Boolean);

function FilterDialog({ items, value, onApply, onClose }) {
  const [f, setF] = useState(value);
  const set = (k, v) => setF({ ...f, [k]: v });
  const genres = [...new Set(items.flatMap((m) => m.genres || []))].sort();
  const years = [...new Set(items.map((m) => m.year).filter(Boolean))].sort((a, b) => b - a);
  const n = items.filter(matches(f)).length;
  // A choice from the address stays in the list, also when nothing has it.
  const options = (list, now) => (now && !list.includes(now) ? [now, ...list] : list).map((x) => <option key={x} value={x}>{x}</option>);
  const pick = (k, label, any, children) => (
    <label class="field"><span class="field-label">{label}</span>
      <select value={f[k]} onChange={(e) => set(k, e.currentTarget.value)}><option value="">{any}</option>{children}</select></label>
  );
  return (
    <Modal title="Filter" label="Filter the library" class="ask" onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); onApply(f); }}>
        <div class="library-filters">
          {pick('type', 'Type', 'Movies and series', <><option value="movie">Movies</option><option value="tv">Series</option></>)}
          {pick('status', 'Status', 'Any', Object.entries(statuses).map(([k, [l]]) => <option key={k} value={k}>{l}</option>))}
          {pick('genre', 'Genre', 'Any', options(genres, f.genre))}
          <div class="library-years">
            {pick('from', 'From year', 'Any', options(years.map(String), f.from))}
            {pick('to', 'Until year', 'Any', options(years.map(String), f.to))}
          </div>
          <Switch label="Only with auto-download off" checked={f.monitor} onChange={(on) => set('monitor', on ? 'off' : '')} />
          <Switch label="Only with missing subtitles" checked={f.subtitles} onChange={(on) => set('subtitles', on ? 'missing' : '')} />
        </div>
        <div class="actions">
          <button type="button" class="plain" disabled={!describe(f).length} onClick={() => setF({ ...none, show: f.show })}>Clear</button>
          <button type="submit" class="primary">Show {plural(n, 'title')}</button>
        </div>
      </form>
    </Modal>
  );
}

export function Library() {
  const { data, error } = useFetch('/library', 15000);
  const [param, change] = useParams();
  const [view, setView] = useState(localStorage.getItem('libraryView') || 'grid');
  const [q, setQ] = useParam('q', '', { replace: true });
  const [filtering, setFiltering] = useState(false);
  const [picked, setPicked] = useState(null); // ids while choosing titles, else null
  const pickView = (v) => { setView(v); localStorage.setItem('libraryView', v); };

  const filter = Object.fromEntries(names.map((k) => [k, param(k)]));
  if (!statuses[filter.status]) filter.status = '';
  filter.show = param('show');
  const playable = onlyPlayable(filter);
  const sort = sorts[param('sort')] ? param('sort') : 'added';
  const words = q.trim().toLowerCase();
  const all = data || [];
  const items = all.filter(matches(filter, words)).sort(sorts[sort][1]);
  const chosen = describe(filter);
  const more = chosen.length - (filter.type ? 1 : 0);
  // How many titles each type has within the other filters.
  const n = (type) => data?.filter(matches({ ...filter, type }, words)).length;

  const toggle = (id) => setPicked(picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id]);
  // Only what is on screen counts, so a filter never hides what you change.
  const selected = picked && items.filter((m) => picked.includes(m.id));
  const box = (m) => <input type="checkbox" class="pick-box" aria-label={`Choose ${m.title}`} checked={picked.includes(m.id)} onChange={() => toggle(m.id)} />;
  // While choosing, a click on a title picks it instead of opening it.
  const pickable = (m) => picked && {
    onClickCapture: (e) => { if (e.target.closest('a')) { e.preventDefault(); e.stopPropagation(); toggle(m.id); } },
  };

  return (
    <section class="full">
      <div class="library-head">
        <h1>Library</h1>
        <Seg icons label="View" value={view} onChange={pickView} options={[['grid', 'Posters', 'grid'], ['list', 'List', 'list']]} />
        {can('manage_library') && <button class="choose" disabled={!data?.length} aria-pressed={!!picked} onClick={() => setPicked(picked ? null : [])}>{picked ? 'Done' : 'Choose'}</button>}
        <SearchField label="Search the library" placeholder="Search by title" value={q} onChange={setQ} />
        <button class="filter" disabled={!data} onClick={() => setFiltering(true)}>Filter{more > 0 && <span class="count">{more}</span>}</button>
        <Seg label="Type" value={filter.type} onChange={(type) => change({ type })} options={[['', 'All', null, n('')], ['movie', 'Movies', null, n('movie')], ['tv', 'Series', null, n('tv')]]} />
        <select aria-label="Sort by" value={sort} onChange={(e) => change({ sort: e.currentTarget.value === 'added' ? '' : e.currentTarget.value })}>
          {Object.entries(sorts).map(([k, [l]]) => <option key={k} value={k}>{l}</option>)}
        </select>
      </div>
      <div class="library-line">
        <span class="muted">{data && plural(items.length, 'title')}</span>
        <Switch label={w.onlyPlayable} checked={playable} onChange={(on) => change(on ? { show: '', status: '' } : { show: 'all' })} />
      </div>
      {more > 0 && <p class="inline library-chosen"><span>{chosen.join(' · ')}</span><button class="link" onClick={() => change(none)}>{w.clearFilters}</button></p>}
      <Error error={error} />
      {!data && !error && <Skeleton kind={view === 'grid' ? 'grid' : 'rows'} n={18} />}
      {view === 'grid' ? (
        <div class="grid one-line">
          {items.map((m) => {
            const card = <Card href={`#/media/${m.id}`} poster={m.posterPath} title={m.title} type={m.type} status={playable ? '' : m.status} hideType={sort === 'rating'}
              year={sort === 'size' && m.size ? bytes(m.size) : m.year} rating={sort === 'rating' ? m.rating : 0} />;
            return <div key={m.id} class={`pickable ${picked?.includes(m.id) ? 'on' : ''}`} {...pickable(m)}>{card}{picked && box(m)}</div>;
          })}
        </div>
      ) : items.length > 0 && (
        <div class="table-wrap">
          <table class={`list titles by-${sort}`}>
            <thead><tr>{picked && <th><span class="sr">Choose</span></th>}<th><span class="sr">Poster</span></th><th>Title</th><th>Type</th><th>Episodes</th><th>Rating</th><th>Size</th><th>Added</th>{!playable && <th>Status</th>}<th>Links</th></tr></thead>
            <tbody>
              {items.map((m) => (
                <tr key={m.id} class={picked ? 'picking' : ''} {...pickable(m)}>
                  {picked && <td class="cell-pick">{box(m)}</td>}
                  <td class="cell-poster"><Thumb path={m.posterPath} /></td>
                  <td class="cell-title"><a href={`#/media/${m.id}`}><strong>{m.title}</strong></a> <span class="muted">{m.year || ''}</span></td>
                  <td>{typeName(m.type)}</td>
                  <td class="nowrap">{m.type !== 'tv' ? '' : m.episodeCount ? `${m.episodeFiles} of ${m.episodeCount}` : 'None yet'}</td>
                  <td class="cell-rating nowrap"><Rating value={m.rating} /></td>
                  <td class="cell-size nowrap">{bytes(m.size)}</td>
                  <td class="cell-added nowrap">{day(m.addedAt)}</td>
                  {!playable && <td class="cell-status nowrap"><Badge status={m.status} />{isLeftAlone(m) && <span class="muted small"> Auto-download off</span>}</td>}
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
      {data && !items.length && <p class="muted">{data.length ? (playable ? w.noPlayable : w.noMatch) : <>Nothing here yet. <a href="#/search">Find something to request.</a></>}</p>}
      {picked && <BulkBar titles={selected} total={items.length} onAll={() => setPicked(items.map((m) => m.id))} onNone={() => setPicked([])}
        onDone={(failed) => setPicked(failed.length ? failed : null)} />}
      {filtering && <FilterDialog items={all} value={filter} onApply={(f) => { change(f); setFiltering(false); }} onClose={() => setFiltering(false)} />}
    </section>
  );
}
