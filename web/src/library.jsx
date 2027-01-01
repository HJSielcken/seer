import { useEffect, useMemo, useState } from 'preact/hooks';
import { bytes, can } from './api.js';
import { useFetch, useParam, useParams } from './hooks.js';
import { Badge, betterChoices, Card, Error, isLeftAlone, qualityName, Rating, SearchField, Seg, Skeleton, Switch, Thumb, typeName } from './components.jsx';
import { Modal } from './dialog.jsx';
import { BulkBar, useChange } from './library-bulk.jsx';
import { isPlayable, useLibraryMenu } from './library-menu.jsx';
import { pressable } from './press.js';
import { findTitles } from './find.js';
import { day, plural } from './format.js';
import { fill, strings } from './strings.js';
import { onTV } from './webos.js';

const w = strings.library;

const statuses = {
  missing: [w.missing, (m) => ['wanted', 'notfound', 'space'].includes(m.status) || (m.status === 'partial' && m.monitored)],
  waiting: ['Waiting for release', (m) => m.status === 'waiting'],
  downloading: ['Downloading', (m) => m.status === 'downloading'],
  ready: ['Ready', (m) => m.status === 'available'],
  partial: [strings.status.partial, (m) => m.status === 'partial'],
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

// Only titles with something to play are shown, unless ?show=all or a status
// is asked for: a status is about what isn't there yet.
const onlyPlayable = (f) => !f.show && !f.status;

// The filters as they are in the address; '' is no filter.
const names = ['type', 'status', 'genre', 'quality', 'better', 'from', 'to', 'monitor', 'subtitles'];
const none = Object.fromEntries(names.map((k) => [k, '']));

// The letter a title is under in the bar of a TV: The, A and An don't count, as
// in Jellyfin, an accent neither, and # is all that begins with something else.
const letters = ['#', ...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'];
const letterOf = (title) => {
  const plain = title.normalize('NFD').replace(/^[^\p{L}\p{N}]+/u, '').replace(/^(the|an?)\s+(?=[\p{L}\p{N}])/iu, '');
  return plain.match(/^[a-z]/i)?.[0].toUpperCase() || '#';
};

// What to look for in the quality of a title: one quality by its key, that it
// follows Settings, or that it has one of its own.
const qualityKey = (m) => (m.resolutions || []).join(',');
const hasQuality = (quality, m) => (quality === 'settings' ? !qualityKey(m) : quality === 'own' ? !!qualityKey(m) : qualityKey(m) === quality);
const qualityLabel = (key) => (key.includes(',') ? qualityName(key.split(',')) : fill(strings.quality.only, { quality: key }));
const qualityWords = (quality) => ({ settings: w.qualityAsInSettings, own: w.qualityOwn }[quality] || qualityLabel(quality));

const matches = (f) => (m) => (!onlyPlayable(f) || isPlayable(m))
  && (!f.type || m.type === f.type)
  && (!f.status || statuses[f.status][1](m))
  && (!f.genre || m.genres?.includes(f.genre))
  && (!f.quality || hasQuality(f.quality, m))
  && (!f.better || (m.upgrades || 'settings') === f.better)
  && (!f.from || m.year >= Number(f.from))
  && (!f.to || (m.year > 0 && m.year <= Number(f.to)))
  && (!f.monitor || !!m.monitored === (f.monitor === 'on'))
  && (!f.subtitles || m.missingSubtitles)
  && (!f.letter || letterOf(m.title) === f.letter);

const describe = (f) => [
  f.type && (f.type === 'tv' ? 'Series' : 'Movies'),
  f.status && statuses[f.status][0],
  f.genre,
  f.quality && qualityWords(f.quality),
  f.better && betterChoices[f.better === 'settings' ? '' : f.better]?.[2],
  f.monitor && (f.monitor === 'on' ? strings.status.autoOn : strings.status.autoOff),
  f.from && f.to ? (f.from === f.to ? f.from : `${f.from} to ${f.to}`) : f.from ? `From ${f.from}` : f.to ? `Until ${f.to}` : '',
  f.subtitles && 'Missing subtitles',
].filter(Boolean);

function FilterDialog({ items, value, onApply, onClose }) {
  const [f, setF] = useState(value);
  const set = (k, v) => setF({ ...f, [k]: v });
  const genres = [...new Set(items.flatMap((m) => m.genres || []))].sort();
  const qualities = [...new Set([...items.map(qualityKey), value.quality])].filter((q) => q && q !== 'settings' && q !== 'own').sort().reverse();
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
          {pick('quality', strings.quality.title, w.any, <>
            <option value="settings">{strings.quality.asInSettings}</option>
            <option value="own">{strings.quality.notAsInSettings}</option>
            {qualities.map((q) => <option key={q} value={q}>{qualityLabel(q)}</option>)}
          </>)}
          {pick('better', strings.better.title, w.any, Object.entries(betterChoices).map(([k, [label]]) => <option key={k} value={k || 'settings'}>{label}</option>))}
          {pick('monitor', strings.title.autoDownload, w.any, <><option value="on">{strings.better.on}</option><option value="off">{strings.better.off}</option></>)}
          <div class="library-years">
            {pick('from', 'From year', 'Any', options(years.map(String), f.from))}
            {pick('to', 'Until year', 'Any', options(years.map(String), f.to))}
          </div>
          <Switch label="Only with missing subtitles" checked={f.subtitles} onChange={(on) => set('subtitles', on ? 'missing' : '')} />
        </div>
        <div class="actions">
          <button type="button" class="plain" disabled={!describe(f).length} onClick={() => setF({ ...none, show: f.show, letter: f.letter })}>Clear</button>
          <button type="submit" class="primary">Show {plural(n, 'title')}</button>
        </div>
      </form>
    </Modal>
  );
}

// Letters without a title can't be picked, so the arrows of the remote skip them.
const Letters = ({ value, has, onChange }) => (
  <div class="letters" role="group" aria-label={strings.tv.byLetter}>
    {['', ...letters].map((l) => <button key={l} type="button" aria-pressed={value === l} disabled={!!l && value !== l && !has.has(l)} onClick={() => onChange(value === l ? '' : l)}>{l || strings.tv.allLetters}</button>)}
  </div>
);

export function Library() {
  const { data, error } = useFetch('/library', 15000);
  const [param, change] = useParams();
  const [view, setView] = useState((!onTV && localStorage.getItem('libraryView')) || 'grid');
  const [q, setQ] = useParam('q', '', { replace: true });
  const [letter, setLetter] = useParam('letter', '', { replace: true });
  const [filtering, setFiltering] = useState(false);
  const [picked, setPicked] = useState(null); // ids while selecting titles, else null
  const pickView = (v) => { setView(v); localStorage.setItem('libraryView', v); };

  const filter = Object.fromEntries(names.map((k) => [k, param(k)]));
  if (!statuses[filter.status]) filter.status = '';
  if (!['on', 'off'].includes(filter.monitor)) filter.monitor = '';
  filter.show = param('show');
  // The menu of a TV has a page for series and one for movies.
  const simple = onTV && !!filter.type;
  filter.letter = simple && letters.includes(letter) ? letter : '';
  const playable = onlyPlayable(filter);
  const sort = sorts[param('sort')] ? param('sort') : 'added';
  // Looked for in all titles, so a typo is only guessed at when nothing has the words, also not behind the filter.
  const found = useMemo(() => (q.trim() ? findTitles(data || [], q) : data || []), [data, q]);
  const items = found.filter(matches(filter)).sort(sorts[sort][1]);
  const chosen = describe(filter);
  const more = chosen.length - (filter.type ? 1 : 0);
  // How many titles each type has within the other filters.
  const n = (type) => data && found.filter(matches({ ...filter, type })).length;

  const manage = can('manage_library');
  const toggle = (id) => setPicked(picked?.includes(id) ? picked.filter((x) => x !== id) : [...(picked || []), id]);
  // What a change failed for stays selected.
  const { change: act, step, dialog } = useChange((failed) => setPicked(picked && failed.length ? failed : null));
  const { openMenu, menus } = useLibraryMenu((m, what) => act([m], what), (m) => setPicked([m.id]));
  useEffect(() => {
    if (!picked) return;
    const key = (e) => { if (e.key === 'Escape' && !step && !document.querySelector('dialog[open]')) { e.preventDefault(); setPicked(null); } };
    document.addEventListener('keydown', key);
    return () => document.removeEventListener('keydown', key);
  }, [!picked, step]);
  // Only what is on screen counts, so a filter never hides what you change.
  const selected = picked && items.filter((m) => picked.includes(m.id));
  const box = (m) => <input type="checkbox" class="pick-box" aria-label={`${w.select} ${m.title}`} checked={picked.includes(m.id)} onChange={() => toggle(m.id)} />;
  // A long press or right click opens the menu of a title. While selecting, it
  // and a click select one more; Ctrl or ⌘ and a click start that too.
  const pickable = (m) => ({
    ...pressable((at) => (picked ? toggle(m.id) : openMenu(m, at))),
    onClickCapture: (e) => {
      if (!picked && !(manage && (e.ctrlKey || e.metaKey))) return;
      if (e.target.closest('a')) { e.preventDefault(); e.stopPropagation(); toggle(m.id); }
    },
  });

  return (
    <section class="full">
      <div class="library-head">
        <h1>{simple ? strings.tv[filter.type === 'tv' ? 'series' : 'movies'] : 'Library'}</h1>
        {!onTV && <Seg icons label="View" value={view} onChange={pickView} options={[['grid', 'Posters', 'grid'], ['list', 'List', 'list']]} />}
        <SearchField label="Search the library" placeholder="Search by title" value={q} onChange={setQ} />
        <button class="filter" disabled={!data} onClick={() => setFiltering(true)}>Filter{more > 0 && <span class="count">{more}</span>}</button>
        {!simple && <Seg label="Type" value={filter.type} onChange={(type) => change({ type })} options={[['', 'All', null, n('')], ['movie', 'Movies', null, n('movie')], ['tv', 'Series', null, n('tv')]]} />}
        <select aria-label="Sort by" value={sort} onChange={(e) => change({ sort: e.currentTarget.value === 'added' ? '' : e.currentTarget.value })}>
          {Object.entries(sorts).map(([k, [l]]) => <option key={k} value={k}>{l}</option>)}
        </select>
      </div>
      {simple && data && <Letters value={filter.letter} onChange={setLetter} has={new Set(found.filter(matches({ ...filter, letter: '' })).map((m) => letterOf(m.title)))} />}
      <div class="library-line">
        <span class="muted">{data && plural(items.length, 'title')}</span>
        {!simple && <Switch label={w.onlyPlayable} checked={playable} onChange={(on) => change(on ? { show: '', status: '' } : { show: 'all' })} />}
      </div>
      {more > 0 && <p class="inline library-chosen"><span>{chosen.join(' · ')}</span><button class="link" onClick={() => change(none)}>{w.clearFilters}</button></p>}
      <Error error={error} />
      {!data && !error && <Skeleton kind={view === 'grid' ? 'grid' : 'rows'} n={18} />}
      {view === 'grid' ? (
        <div class="grid one-line">
          {items.map((m) => {
            const card = <Card href={`#/media/${m.id}`} poster={m.posterPath} title={m.title} type={m.type} status={playable ? '' : m.status} hideType={simple || sort === 'rating'}
              year={sort === 'size' && m.size ? bytes(m.size) : m.year} rating={sort === 'rating' ? m.rating : 0} />;
            return <div key={m.id} class={`pickable pressable ${picked?.includes(m.id) ? 'on' : ''}`} {...pickable(m)}>{card}{picked && box(m)}</div>;
          })}
        </div>
      ) : items.length > 0 && (
        <div class="table-wrap">
          <table class={`list titles by-${sort}`}>
            <thead><tr>{picked && <th><span class="sr">{w.select}</span></th>}<th><span class="sr">Poster</span></th><th>Title</th><th>Type</th><th>Episodes</th><th>Rating</th><th>Size</th><th>Added</th>{!playable && <th>Status</th>}<th>Links</th></tr></thead>
            <tbody>
              {items.map((m) => (
                <tr key={m.id} class={`pressable ${picked ? 'picking' : ''}`} {...pickable(m)}>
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
      {picked && <BulkBar titles={selected} total={items.length} step={step} onAct={(what) => act(selected, what)}
        onAll={() => setPicked(items.map((m) => m.id))} onNone={() => setPicked([])} onStop={() => setPicked(null)} />}
      {menus}
      {dialog}
      {filtering && <FilterDialog items={data || []} value={filter} onApply={(f) => { change(f); setFiltering(false); }} onClose={() => setFiltering(false)} />}
    </section>
  );
}
