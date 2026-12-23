// Pick download: what the indexers have for a movie, season or episode. The best
// one is on top, the others are short rows that open. Searching with other
// words and what doesn't fit your settings stay folded away.
import { Fragment } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import { api, bytes } from './api.js';
import { Error, Seg } from './components.jsx';
import { ask, Modal, toast } from './dialog.jsx';
import { epCode, plural, qualityName, releaseKind } from './format.js';
import { useFetch } from './hooks.js';
import { Icon } from './icons.jsx';

const sorters = {
  score: (a, b) => b.score - a.score,
  seeders: (a, b) => b.seeders - a.seeders,
  size: (a, b) => b.size - a.size,
};

const quality = (r) => qualityName(r.info);
const kind = (r) => releaseKind(r.info) || 'Unknown kind';
const size = (r) => [bytes(r.size), r.mbPerHour > 0 && `${(r.mbPerHour / 1000).toFixed(1)} GB per hour`, plural(r.seeders, 'seeder')].filter(Boolean).join(' · ');
const same = (r) => r.infoHash || `${r.indexer} ${r.title}`;
const keyOf = (r) => `${r.infoHash} ${r.indexer} ${r.title}`;

// The server's reasons (internal/release and internal/core) as people say
// them. Those not listed read well as they are.
const reasons = {
  'different IMDb id': 'a different title',
  'title does not match': 'a different title',
  'wrong year': 'from another year',
  'no year in name': 'no year in the name, so it may be another movie',
  'movie collection': 'a collection of movies',
  'no season or episode in name': 'no episode number in the name',
  'wrong season': 'another season',
  'contains other seasons': 'has other seasons too',
  'single episode, wanted season pack': 'only one episode',
  'wrong episode': 'another episode',
  'looks like an episode': 'an episode of a series',
  'cam/telesync': 'filmed in a cinema',
  'unknown resolution': 'unknown quality',
  'not enough seeders': 'too few seeders',
  'no info hash': "can't be tracked",
  blocklisted: 'blocked',
  'blocklisted by name': 'blocked',
  'moved to another title before': 'the wrong file, moved to another title',
};
const inWords = (reason) => {
  const resolution = reason.match(/^resolution (\S+) not allowed$/)?.[1];
  return resolution ? `${resolution === '2160p' ? '4K' : resolution} isn't one of your qualities` : reasons[reason] || reason;
};
const why = (r) => {
  const text = [...new Set(r.rejected.map(inWords))].join(', ');
  return text.charAt(0).toUpperCase() + text.slice(1);
};

// Sites is where a release is from, each a link to its page there.
const Site = ({ indexer, infoUrl }) => infoUrl
  ? <a class="site" href={infoUrl} target="_blank" rel="noreferrer" title={`Open on ${indexer}`}>{indexer}<Icon name="link" size={14} /></a>
  : indexer;
const Sites = ({ r }) => [r, ...(r.also || [])].map((p, i, all) => (
  <Fragment key={p.indexer}><span class="nowrap"><Site indexer={p.indexer} infoUrl={p.infoUrl} />{i < all.length - 1 && ','}</span> </Fragment>
));

// How long new results still go in place by themselves after the first ones.
const SETTLE_MS = 3000;

const listed = (names) => names.length > 2 ? `${names.length} sites` : names.join(' and ');

// useSearch follows a search while the sites answer. What is on screen stays
// where it is once you use it or had it for a moment: a new release that fits
// then waits in `fresh` until you ask for it.
function useSearch(path) {
  const [state, set] = useState({ loading: true });
  const held = useRef({});
  useEffect(() => {
    const stop = new AbortController();
    held.current = {};
    set({ loading: true });
    const on = (now) => set((s) => {
      const shown = s.data?.releases || [];
      const fits = shown.some((r) => !r.rejected.length);
      if (fits && !held.current.since) held.current.since = Date.now();
      const hold = fits && (held.current.touched || Date.now() - held.current.since > SETTLE_MS);
      if (!hold) return { data: now, latest: now, fresh: 0 };
      const known = new Set(shown.map(same));
      const more = now.releases.filter((r) => !known.has(same(r)));
      const misfits = more.filter((r) => r.rejected.length);
      return { data: { ...now, releases: [...shown, ...misfits] }, latest: now, fresh: more.length - misfits.length };
    });
    api.stream(path, on, stop.signal).catch((error) => { if (!stop.signal.aborted) set((s) => ({ ...s, error, loading: false })); });
    return () => stop.abort();
  }, [path]);
  const show = () => set((s) => ({ data: s.latest, latest: s.latest, fresh: 0 }));
  return { ...state, show, touch: () => { held.current.touched = true; } };
}

function Get({ r, busy, onGrab }) {
  return <button class="primary" disabled={busy} onClick={() => onGrab(r)}><Icon name="activity" size={16} />Download</button>;
}

function Row({ r, open, onToggle, ...get }) {
  return (
    <div class={`offer ${r.rejected.length ? 'unfit' : ''}`}>
      <button class="offer-head" aria-expanded={open} onClick={onToggle}>
        <b>{quality(r) || '?'}</b>
        <span class="grow"><strong>{kind(r)}</strong><span class="muted small block">{size(r)}</span>
          {r.rejected.length > 0 && <span class="bad small block">{why(r)}</span>}</span>
        <Icon name={open ? 'open' : 'right'} />
      </button>
      {open && <div class="offer-more"><p class="muted small wrap">{r.title}<br />From <Sites r={r} /></p><Get r={r} {...get} /></div>}
    </div>
  );
}

export function Releases({ mediaId, title, season, episode, onClose, onGrab }) {
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  const [other, setOther] = useState(''); // one of its other titles, searched with instead
  const [suggest, setSuggest] = useState(false); // the other titles under the search field
  const [moreTitles, setMoreTitles] = useState(false);
  const [searching, setSearching] = useState(false);
  const [only, setOnly] = useState('');
  const [sort, setSort] = useState('score');
  const [open, setOpen] = useState('');
  const [showUnfit, setShowUnfit] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const toggle = useRef();
  const params = new URLSearchParams();
  if (season || episode) { params.set('season', season); params.set('episode', episode); }
  if (q) params.set('q', q);
  if (other) params.set('title', other);
  const qs = params.toString() ? `?${params}` : '';
  const { data, error, loading, fresh, show, touch } = useSearch(`/media/${mediaId}/releases${qs}`);
  const list = useRef();
  const { data: alternate } = useFetch(`/media/${mediaId}/titles`);

  const search = (words, title = '') => {
    setText(words); setQ(words); setOther(title); setSearching(false);
    setSuggest(false); setMoreTitles(false); setOnly(''); setOpen(''); setShowUnfit(false); setErr(null);
    // The field or button that had the focus goes away.
    toggle.current?.focus();
  };
  const grab = async (r) => {
    const { current } = data;
    const unfit = r.rejected.length ? `It doesn't fit your settings: ${r.rejected.map(inWords).filter((w, i, l) => l.indexOf(w) === i).join(', ')}.` : '';
    let replace = false;
    if (current) {
      replace = await ask({
        title: `Replace the ${current > 1 ? `${current} files` : 'file'} you have?`,
        text: unfit,
        options: [{ label: 'Replace', value: true, kind: 'primary' }, { label: 'Keep both', value: false }],
      });
      if (replace === null) return;
    } else if (unfit && !await ask({ title: 'Download this anyway?', text: unfit, options: [{ label: 'Download anyway', value: true, kind: 'primary' }] })) return;
    setErr(null);
    setBusy(true);
    try {
      await api.post(`/media/${mediaId}/grab`, { release: r, season, episode, replace });
      toast('Download started.');
      onGrab();
    } catch (e) { setErr(e); setBusy(false); }
  };

  const all = data?.releases || [];
  const fit = all.filter((r) => !r.rejected.length);
  const unfit = all.filter((r) => r.rejected.length);
  // The server puts the best first, so the qualities are in your order too.
  const qualities = [...new Set(fit.map(quality))];
  const [best, ...others] = only ? fit.filter((r) => quality(r) === only) : fit;
  const row = (r) => <Row key={keyOf(r)} r={r} open={open === keyOf(r)} onToggle={() => setOpen(open === keyOf(r) ? '' : keyOf(r))} busy={busy} onGrab={grab} />;
  const failed = (data?.errors || []).map((e) => e.split(': ')[0]);
  const asked = q || other;
  const titles = (alternate || []).filter((t) => t !== other);
  const waiting = data?.waiting || [];
  const done = data && !waiting.length;
  const unfitOpen = showUnfit || (done && !fit.length);
  const label = episode ? `, ${epCode(season, episode)}` : season ? `, season ${season}` : '';

  return (
    <Modal title="Pick download" about={`${title}${label}`} class="picker releases-picker" onClose={onClose}
      tools={<button ref={toggle} type="button" class="icon plain" aria-label="Search with other words" title="Search with other words" aria-expanded={searching} onClick={() => setSearching(!searching)}><Icon name="search" /></button>}>
      {searching && (
        <form class="picker-bar release-search" onSubmit={(e) => { e.preventDefault(); search(text.trim()); }}>
          <label for="release-words">Search with other words</label>
          <input id="release-words" type="search" ref={(el) => el && !el.dataset.met && (el.dataset.met = '1', el.focus())} placeholder={`${title} 1080p`} value={text} onInput={(e) => setText(e.currentTarget.value)} />
          <button type="submit">Search</button>
          {titles.length > 0 && (
            <div class="suggestions">
              <button type="button" class="suggestions-head" aria-expanded={suggest} onClick={() => setSuggest(!suggest)}>
                <span class="grow">Alternate titles <span class="muted">({titles.length})</span></span><Icon name={suggest ? 'open' : 'right'} /></button>
              {suggest && titles.map((t) => <button type="button" class="suggestion" key={t} onClick={() => search('', t)}><Icon name="search" size={16} /><span class="wrap">{t}{label && <span class="muted">{label}</span>}</span></button>)}
            </div>
          )}
        </form>
      )}
      {asked && !searching && (
        <div class="picker-bar"><p class="searched"><span class="wrap">Results for <strong>{asked}</strong></span><button type="button" class="link" onClick={() => search('')}>Clear</button></p></div>
      )}
      {qualities.length > 1 && (
        <div class="picker-bar"><Seg label="Quality" value={only} onChange={(v) => { setOnly(v); setOpen(''); }}
          options={[['', `All (${fit.length})`], ...qualities.map((x) => [x, `${x} (${fit.filter((r) => quality(r) === x).length})`])]} /></div>
      )}
      {data && (
        <div class="picker-bar"><div class="search-state" role="status">
          {waiting.length > 0 ? <span class="spinner" /> : <Icon name={failed.length ? 'warn' : 'check'} size={18} />}
          <span class="grow">{waiting.length > 0 ? `Still searching ${listed(waiting)}` : failed.length ? `No answer from ${listed(failed)}` : `All ${data.sites} sites searched`}</span>
          {fresh > 0 && <button type="button" class="primary" onClick={() => { show(); setOpen(''); list.current.scrollTo({ top: 0 }); }}>Show {fresh} new {fresh === 1 ? 'result' : 'results'}</button>}
        </div></div>
      )}
      <div class="picker-list" ref={list} onScroll={touch} onPointerDown={touch} onKeyDown={touch}>
        <Error error={error || err} />
        {loading && <div class="release-wait" role="status"><div class="spinner" /><p class="muted">{asked ? `Searching for ${asked}…` : 'Searching…'}</p></div>}
        {best && (
          <div class="best">
            <div class="best-head"><b>{quality(best)}</b><span class="tag have">{only ? `Best in ${only}` : 'Best match'}</span></div>
            <div><strong>{kind(best)}</strong><span class="muted small block">{size(best)} · <Sites r={best} /></span></div>
            <span class="muted small wrap">{best.title}</span>
            <Get r={best} busy={busy} onGrab={grab} />
          </div>
        )}
        {others.length > 0 && (
          <>
            <div class="offers-head"><span class="muted small">{others.length} more that {others.length === 1 ? 'fits' : 'fit'}</span>
              <select aria-label="Sort" value={sort} onChange={(e) => setSort(e.currentTarget.value)}>
                <option value="score">Best first</option>
                <option value="seeders">Most seeders</option>
                <option value="size">Largest</option>
              </select>
            </div>
            {[...others].sort(sorters[sort]).map(row)}
          </>
        )}
        {data && !done && !fit.length && <div class="best"><h3>Nothing that fits yet</h3><span class="muted">Results show up here as soon as a site has them.</span></div>}
        {done && !fit.length && (
          <div class="best">
            <h3 class="wrap">{unfit.length ? 'Nothing fits your settings' : asked ? `Nothing for ${asked}` : 'No indexer has this yet'}</h3>
            {!unfit.length && q && <span class="muted">Try fewer words.</span>}
            {!unfit.length && !searching && <button type="button" onClick={() => setSearching(true)}><Icon name="search" size={16} />Search with other words</button>}
            {titles.length > 0 && !searching && (
              <div class="other-titles"><span class="muted small">Search with an alternate title</span>
                {(moreTitles || titles.length <= 3 ? titles : titles.slice(0, 3)).map((t) => <button type="button" key={t} onClick={() => search('', t)}><Icon name="search" size={16} /><span class="wrap">{t}</span></button>)}
                {titles.length > 3 && !moreTitles && <button type="button" class="link" onClick={() => setMoreTitles(true)}>More titles</button>}</div>
            )}
          </div>
        )}
        {unfit.length > 0 && (
          <div class="unfits">
            <button class="unfits-head" aria-expanded={unfitOpen} disabled={done && !fit.length} onClick={() => setShowUnfit(!showUnfit)}>
              {unfit.length} that {unfit.length === 1 ? "doesn't" : "don't"} fit your settings{!(done && !fit.length) && <Icon name={unfitOpen ? 'open' : 'right'} />}</button>
            {unfitOpen && unfit.map(row)}
          </div>
        )}
      </div>
    </Modal>
  );
}
