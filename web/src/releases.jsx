// Pick download: what the sites have for a movie, season or episode. The best
// one is on top, the others are short rows that open. Searching with other
// words and what doesn't fit your settings stay folded away.
import { useRef, useState } from 'preact/hooks';
import { api, bytes } from './api.js';
import { Error, Seg } from './components.jsx';
import { ask, Modal, toast } from './dialog.jsx';
import { epCode, plural } from './format.js';
import { useFetch } from './hooks.js';
import { Icon } from './icons.jsx';

const sorters = {
  score: (a, b) => b.score - a.score,
  seeders: (a, b) => b.seeders - a.seeders,
  size: (a, b) => b.size - a.size,
};

const quality = (r) => (r.info.resolution === '2160p' ? '4K' : r.info.resolution);
const sources = { bluray: 'Blu-ray', webdl: 'WEB-DL', webrip: 'WEBRip', remux: 'Remux', hdtv: 'HDTV', dvd: 'DVD' };
const kind = (r) => [sources[r.info.source] || r.info.source, r.info.codec === 'av1' ? 'AV1' : r.info.codec].filter(Boolean).join(', ') || 'Unknown kind';
const size = (r) => [bytes(r.size), plural(r.seeders, 'seed')].filter(Boolean).join(' · ');
const keyOf = (r) => `${r.infoHash} ${r.indexer} ${r.title}`;

// The server's reasons (internal/release and internal/core) as people say
// them. Those not listed read well as they are.
const reasons = {
  'different IMDb id': 'a different title',
  'title does not match': 'a different title',
  'wrong year': 'from another year',
  'movie collection': 'a collection of movies',
  'no season or episode in name': "doesn't say which episode it is",
  'wrong season': 'another season',
  'contains other seasons': 'has other seasons too',
  'single episode, wanted season pack': 'only one episode',
  'wrong episode': 'another episode',
  'looks like an episode': 'an episode of a series',
  'cam/telesync': 'filmed in a cinema',
  'unknown resolution': 'unknown quality',
  'not enough seeders': 'too few seeds',
  'no info hash': "can't be recognised later",
  blocklisted: 'blocked before',
  'blocklisted by name': 'blocked before',
};
const inWords = (reason) => {
  const resolution = reason.match(/^resolution (\S+) not allowed$/)?.[1];
  return resolution ? `${resolution === '2160p' ? '4K' : resolution} isn't one of your qualities` : reasons[reason] || reason;
};
const why = (r) => {
  const text = [...new Set(r.rejected.map(inWords))].join(', ');
  return text.charAt(0).toUpperCase() + text.slice(1);
};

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
      {open && <div class="offer-more"><p class="muted small wrap">{r.title}<br />From {r.indexer}</p><Get r={r} {...get} /></div>}
    </div>
  );
}

export function Releases({ mediaId, title, season, episode, onClose, onGrab }) {
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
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
  const qs = params.toString() ? `?${params}` : '';
  const { data, error, loading } = useFetch(`/media/${mediaId}/releases${qs}`, 0, { fresh: true });

  const search = (words) => {
    setText(words); setQ(words); setSearching(false);
    setOnly(''); setOpen(''); setShowUnfit(false); setErr(null);
    // The field or button that had the focus goes away.
    toggle.current?.focus();
  };
  const grab = async (r) => {
    const { current } = data;
    const unfit = r.rejected.length ? `It doesn't fit your settings: ${r.rejected.map(inWords).filter((w, i, l) => l.indexOf(w) === i).join(', ')}.` : '';
    let replace = false;
    if (current) {
      replace = await ask({
        title: current > 1 ? `You already have ${current} files` : 'You already have a file',
        text: `${unfit} Replacing removes ${current > 1 ? 'them' : 'it'} once the new download is in the library. With both, you choose a version in Jellyfin.`.trim(),
        options: [{ label: `Replace the current ${current > 1 ? 'files' : 'file'}`, value: true, kind: 'primary' }, { label: 'Keep both', value: false }],
      });
      if (replace === null) return;
    } else if (unfit && !await ask({ title: 'Download this anyway?', text: unfit, options: [{ label: 'Download anyway', value: true, kind: 'primary' }] })) return;
    setErr(null);
    setBusy(true);
    try {
      await api.post(`/media/${mediaId}/grab`, { release: r, season, episode, replace });
      toast('Sent to qBittorrent.');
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
  const unfitOpen = showUnfit || !fit.length;
  const label = episode ? `, ${epCode(season, episode)}` : season ? `, season ${season}` : '';

  return (
    <Modal title="Pick download" about={`${title}${label}`} class="picker releases-picker" onClose={onClose}
      tools={<button ref={toggle} type="button" class="icon plain" aria-label="Search with other words" title="Search with other words" aria-expanded={searching} onClick={() => setSearching(!searching)}><Icon name="search" /></button>}>
      {searching && (
        <form class="picker-bar release-search" onSubmit={(e) => { e.preventDefault(); search(text.trim()); }}>
          <label for="release-words">Search with other words</label>
          <input id="release-words" type="search" ref={(el) => el && !el.dataset.met && (el.dataset.met = '1', el.focus())} placeholder={`${title} 1080p`} value={text} onInput={(e) => setText(e.currentTarget.value)} />
          <button type="submit">Search</button>
        </form>
      )}
      {q && !searching && (
        <div class="picker-bar"><p class="searched"><span class="wrap">Results for <strong>{q}</strong></span><button type="button" class="link" onClick={() => search('')}>Clear</button></p></div>
      )}
      {qualities.length > 1 && (
        <div class="picker-bar"><Seg label="Quality" value={only} onChange={(v) => { setOnly(v); setOpen(''); }}
          options={[['', `All (${fit.length})`], ...qualities.map((x) => [x, `${x} (${fit.filter((r) => quality(r) === x).length})`])]} /></div>
      )}
      <div class="picker-list">
        <Error error={error || err} />
        {loading && <div class="release-wait" role="status"><div class="spinner" /><p class="muted">{q ? `Searching for ${q}…` : 'Looking for downloads…'}</p></div>}
        {failed.length > 0 && (
          <div class="warn small"><Icon name="warn" size={16} /><div>{failed.join(' and ')} didn't answer, so some downloads may be missing.
            <details class="muted"><summary>What went wrong</summary>{data.errors.map((e) => <div class="wrap" key={e}>{e}</div>)}</details></div></div>
        )}
        {best && (
          <div class="best">
            <div class="best-head"><b>{quality(best)}</b><span class="tag have">{only ? `Best in ${only}` : 'Best match'}</span></div>
            <div><strong>{kind(best)}</strong><span class="muted small block">{size(best)} · {best.indexer}</span></div>
            <span class="muted small wrap">{best.title}</span>
            <Get r={best} busy={busy} onGrab={grab} />
          </div>
        )}
        {others.length > 0 && (
          <>
            <div class="offers-head"><span class="muted small">{others.length} more that {others.length === 1 ? 'fits' : 'fit'}</span>
              <select aria-label="Sort" value={sort} onChange={(e) => setSort(e.currentTarget.value)}>
                <option value="score">Best first</option>
                <option value="seeders">Most seeds</option>
                <option value="size">Largest</option>
              </select>
            </div>
            {[...others].sort(sorters[sort]).map(row)}
          </>
        )}
        {data && !fit.length && (
          <div class="best">
            <h3>{unfit.length ? 'Nothing fits your settings' : 'Nothing found'}</h3>
            <span class="muted">{unfit.length ? `seer found ${plural(unfit.length, 'download')}, but ${unfit.length === 1 ? "it doesn't" : 'none of them'} fit. You can still pick one below, or search with other words.`
              : q ? `No downloads for ${q}. Try fewer words, such as only the title.` : 'None of your sites has a download for this yet.'}</span>
            {!unfit.length && !searching && <button type="button" onClick={() => setSearching(true)}><Icon name="search" size={16} />Search with other words</button>}
          </div>
        )}
        {unfit.length > 0 && (
          <div class="unfits">
            <button class="unfits-head" aria-expanded={unfitOpen} disabled={!fit.length} onClick={() => setShowUnfit(!showUnfit)}>
              {unfit.length} that {unfit.length === 1 ? "doesn't" : "don't"} fit your settings{fit.length > 0 && <Icon name={unfitOpen ? 'open' : 'right'} />}</button>
            {unfitOpen && unfit.map(row)}
          </div>
        )}
      </div>
    </Modal>
  );
}
