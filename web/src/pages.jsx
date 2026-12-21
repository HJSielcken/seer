import { useState, useEffect } from 'preact/hooks';
import { api, img, bytes, eta } from './api.js';
import { useFetch } from './hooks.js';
import { Badge, Card, Error, Poster, Progress, Spinner } from './components.jsx';

// ------------------------------------------------------------ Discover

export function Discover() {
  const [q, setQ] = useState(sessionStorage.getItem('q') || '');
  const [term, setTerm] = useState(q);
  useEffect(() => {
    const t = setTimeout(() => { setTerm(q.trim()); sessionStorage.setItem('q', q); }, 350);
    return () => clearTimeout(t);
  }, [q]);
  const path = term ? `/discover/search?q=${encodeURIComponent(term)}` : '/discover/trending';
  const { data, error, loading } = useFetch(path);
  return (
    <section>
      <input class="search" type="search" placeholder="Search movies and shows…" value={q}
        onInput={(e) => setQ(e.currentTarget.value)} autofocus />
      <h2>{term ? `Results for “${term}”` : 'Trending this week'}</h2>
      <Error error={error} />
      {loading && !data && <Spinner />}
      <div class="grid">
        {data?.results?.map((r) => (
          <Card key={r.type + r.tmdbId} href={`#/tmdb/${r.type}/${r.tmdbId}`} poster={r.posterPath}
            title={r.title} year={r.year} type={r.type} status={r.status} />
        ))}
      </div>
      {data && !data.results?.length && <p class="muted">Nothing found.</p>}
    </section>
  );
}

// ------------------------------------------------------------ TMDB details + request

export function Details({ type, id }) {
  const { data, error, reload } = useFetch(`/tmdb/${type}/${id}`);
  const [busy, setBusy] = useState(false);
  const [reqErr, setReqErr] = useState(null);
  const [seasons, setSeasons] = useState(null);

  if (error) return <Error error={error} />;
  if (!data) return <Spinner />;
  const item = data.movie || data.show;
  const lib = data.library;
  const title = item.title || item.name;
  const year = (item.release_date || item.first_air_date || '').slice(0, 4);
  const regular = (item.seasons || []).filter((s) => s.season_number > 0);
  const picked = seasons ?? regular.map((s) => s.season_number);
  const monitoredSeasons = new Set((lib?.episodes || []).filter((e) => e.monitored).map((e) => e.season));

  const request = async () => {
    setBusy(true); setReqErr(null);
    try {
      await api.post('/requests', { type, tmdbId: Number(id), seasons: type === 'tv' ? picked : [] });
      await reload();
    } catch (e) { setReqErr(e); }
    setBusy(false);
  };
  const toggle = (n) => setSeasons(picked.includes(n) ? picked.filter((x) => x !== n) : [...picked, n].sort((a, b) => a - b));

  return (
    <section class="details">
      {item.backdrop_path && <div class="backdrop" style={{ backgroundImage: `url(${img(item.backdrop_path, 'w1280')})` }} />}
      <div class="details-head">
        <Poster path={item.poster_path} title={title} />
        <div>
          <h1>{title} <span class="muted">{year}</span></h1>
          <p class="muted">
            {(item.genres || []).map((g) => g.name).join(', ')}
            {item.runtime ? ` · ${item.runtime} min` : ''}
            {item.number_of_seasons ? ` · ${item.number_of_seasons} seasons` : ''}
            {item.status ? ` · ${item.status}` : ''}
          </p>
          {lib && <p><Badge status={lib.media.status} /> <a href={`#/media/${lib.media.id}`}>Open in library →</a></p>}
          <p>{item.overview}</p>
        </div>
      </div>

      {type === 'tv' && (
        <div class="seasons-pick">
          <h3>Seasons</h3>
          {regular.map((s) => (
            <label key={s.season_number} class="check">
              <input type="checkbox" checked={picked.includes(s.season_number)} onChange={() => toggle(s.season_number)} />
              {s.name} <span class="muted">({s.episode_count} ep{s.air_date ? `, ${s.air_date.slice(0, 4)}` : ''})</span>
              {monitoredSeasons.has(s.season_number) && <span class="badge wanted">Requested</span>}
            </label>
          ))}
        </div>
      )}
      <Error error={reqErr} />
      {!(type === 'movie' && lib?.media.monitored) && (
        <button class="primary" disabled={busy || (type === 'tv' && !picked.length)} onClick={request}>
          {busy ? 'Requesting…' : type === 'tv' ? `Request ${picked.length} season${picked.length === 1 ? '' : 's'}` : 'Request'}
        </button>
      )}
    </section>
  );
}

// ------------------------------------------------------------ Library

export function Library() {
  const { data, error } = useFetch('/library', 15000);
  const [filter, setFilter] = useState('all');
  const items = (data || []).filter((m) =>
    filter === 'all' ? true : filter === 'movie' || filter === 'tv' ? m.type === filter : m.status === filter);
  return (
    <section>
      <div class="tabs">
        {[['all', 'All'], ['movie', 'Movies'], ['tv', 'Series'], ['wanted', 'Missing'], ['downloading', 'Downloading']].map(([k, l]) => (
          <button key={k} class={filter === k ? 'on' : ''} onClick={() => setFilter(k)}>{l}</button>
        ))}
      </div>
      <Error error={error} />
      {!data && <Spinner />}
      <div class="grid">
        {items.map((m) => (
          <Card key={m.id} href={`#/media/${m.id}`} poster={m.posterPath} title={m.title} year={m.year} type={m.type}
            status={m.status} />
        ))}
      </div>
      {data && !items.length && <p class="muted">Nothing here yet. Find something on Discover.</p>}
    </section>
  );
}

// ------------------------------------------------------------ Library item

export function Media({ id }) {
  const { data, error, reload } = useFetch(`/media/${id}`, 10000);
  const [manual, setManual] = useState(null); // {season, episode}
  const [open, setOpen] = useState({});
  const [msg, setMsg] = useState('');

  if (error) return <Error error={error} />;
  if (!data) return <Spinner />;
  const { media: m, episodes, downloads, files = [] } = data;
  const seasons = [...new Set(episodes.map((e) => e.season))].sort((a, b) => (a === 0) - (b === 0) || a - b);
  const today = new Date().toISOString().slice(0, 10);

  const search = async () => { await api.post(`/media/${id}/search`); setMsg('Searching in the background…'); setTimeout(reload, 5000); };
  const monitor = async () => { await api.patch(`/media/${id}`, { monitored: !m.monitored }); reload(); };
  const remove = async () => {
    if (!confirm(`Remove ${m.title} from seer? Files on disk are not touched.`)) return;
    await api.del(`/media/${id}`); location.hash = '#/library';
  };

  return (
    <section class="details">
      {m.backdropPath && <div class="backdrop" style={{ backgroundImage: `url(${img(m.backdropPath, 'w1280')})` }} />}
      <div class="details-head">
        <Poster path={m.posterPath} title={m.title} />
        <div>
          <h1>{m.title} <span class="muted">{m.year || ''}</span></h1>
          <p><Badge status={m.status} />{m.type === 'tv' && <span class="muted"> {m.episodeFiles}/{m.episodeCount} episodes</span>}</p>
          <p class="clamp">{m.overview}</p>
          <div class="actions">
            <button class="primary" onClick={search}>Search now</button>
            {m.type === 'movie' && <button onClick={() => setManual({ season: 0, episode: 0 })}>Manual search</button>}
            <button onClick={monitor}>{m.monitored ? 'Unmonitor' : 'Monitor'}</button>
            <a class="button" href={`#/tmdb/${m.type}/${m.tmdbId}`}>{m.type === 'tv' ? 'Request seasons' : 'TMDB info'}</a>
            <button class="danger" onClick={remove}>Remove</button>
          </div>
          {msg && <p class="muted">{msg}</p>}
        </div>
      </div>

      {manual && <Releases mediaId={id} {...manual} onClose={() => setManual(null)} onGrab={() => { setManual(null); reload(); }} />}

      {m.type === 'tv' && seasons.map((sn) => {
        const eps = episodes.filter((e) => e.season === sn);
        const have = eps.filter((e) => e.hasFile).length;
        const isOpen = open[sn] ?? false;
        return (
          <div class="season" key={sn}>
            <div class="season-head" onClick={() => setOpen({ ...open, [sn]: !isOpen })}>
              <strong>{sn === 0 ? 'Specials' : `Season ${sn}`}</strong>
              <span class="muted">{have}/{eps.length}</span>
              {eps.some((e) => e.monitored) && <span class="badge wanted">Monitored</span>}
              <button class="small" onClick={(e) => { e.stopPropagation(); setManual({ season: sn, episode: 0 }); }}>Search</button>
            </div>
            {isOpen && (
              <table class="episodes">
                <tbody>
                  {eps.map((e) => (
                    <tr key={e.id} class={e.hasFile ? 'have' : e.airDate && e.airDate <= today ? (e.monitored ? 'missing' : '') : 'future'}>
                      <td>{e.episode}</td>
                      <td>{e.title}</td>
                      <td class="muted nowrap">{e.airDate}</td>
                      <td>{e.hasFile ? '✓' : ''}</td>
                      <td><button class="small" onClick={() => setManual({ season: sn, episode: e.episode })}>🔍</button></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        );
      })}

      {files.length > 0 && (
        <>
          <h3>Files</h3>
          <div class="files">
            {files.map((f) => <FileRow key={f.id} f={f} reload={reload} />)}
          </div>
        </>
      )}

      {downloads.length > 0 && (
        <>
          <h3>History</h3>
          <DownloadList items={downloads} reload={reload} />
        </>
      )}
    </section>
  );
}

const subLabels = { embedded: 'in file', sidecar: '.srt', downloaded: 'downloaded', missing: 'missing' };

function FileRow({ f, reload }) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const run = async () => {
    setBusy(true); setErr(null);
    try { await api.post(`/files/${f.id}/subtitles`); reload(); } catch (e) { setErr(e); }
    setBusy(false);
  };
  const langs = Object.entries(f.subtitles || {});
  return (
    <div class="file small">
      <code>{f.path}</code> <span class="muted">{bytes(f.size)}</span>
      <div class="subs">
        {langs.map(([l, st]) => <span key={l} class={`badge sub-${st}`}>{l.toUpperCase()} {subLabels[st] || st}</span>)}
        {!langs.length && <span class="muted">subtitles not checked yet</span>}
        <button class="small" disabled={busy} onClick={run}>{busy ? 'Looking…' : 'Find subtitles'}</button>
      </div>
      <Error error={err} />
    </div>
  );
}

// ------------------------------------------------------------ Manual search

const sorters = {
  score: (a, b) => (a.rejected.length > 0) - (b.rejected.length > 0) || b.score - a.score,
  seeders: (a, b) => b.seeders - a.seeders,
  size: (a, b) => b.size - a.size,
};

function Releases({ mediaId, season, episode, onClose, onGrab }) {
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  const [sort, setSort] = useState('score');
  const params = new URLSearchParams();
  if (season || episode) { params.set('season', season); params.set('episode', episode); }
  if (q) params.set('q', q);
  const qs = params.toString() ? `?${params}` : '';
  const { data, error, loading } = useFetch(`/media/${mediaId}/releases${qs}`);
  const [showRejected, setShowRejected] = useState(false);
  const [err, setErr] = useState(null);
  const grab = async (r) => {
    if (r.rejected.length && !confirm(`This release was rejected (${r.rejected.join(', ')}). Grab anyway?`)) return;
    try {
      await api.post(`/media/${mediaId}/grab`, { release: r, season, episode });
      onGrab();
    } catch (e) { setErr(e); }
  };
  const list = (data?.releases || []).filter((r) => showRejected || !r.rejected.length).sort(sorters[sort]);
  const rejected = (data?.releases || []).filter((r) => r.rejected.length).length;
  const label = episode ? `S${String(season).padStart(2, '0')}E${String(episode).padStart(2, '0')}` : season ? `Season ${season}` : '';
  return (
    <div class="panel">
      <div class="panel-head">
        <strong>Releases {label}</strong>
        <button class="small" onClick={onClose}>Close</button>
      </div>
      <form class="release-tools" onSubmit={(e) => { e.preventDefault(); setQ(text.trim()); }}>
        <input type="search" placeholder="Custom search text (optional)" value={text} onInput={(e) => setText(e.currentTarget.value)} />
        <button type="submit" class="small">Search</button>
        <select value={sort} onChange={(e) => setSort(e.currentTarget.value)}>
          <option value="score">Best first</option>
          <option value="seeders">Most seeders</option>
          <option value="size">Largest</option>
        </select>
      </form>
      {loading && <Spinner />}
      <Error error={error || err} />
      {data?.errors?.map((e) => <div class="warn" key={e}>{e}</div>)}
      {data && (
        <label class="check"><input type="checkbox" checked={showRejected} onChange={() => setShowRejected(!showRejected)} />
          Show rejected ({rejected})</label>
      )}
      <div class="releases">
        {list.map((r) => (
          <div class={`release ${r.rejected.length ? 'rejected' : ''}`} key={r.infoHash + r.indexer}>
            <div class="release-title">{r.title}</div>
            <div class="muted small">
              {r.indexer} · {bytes(r.size)} · {r.seeders} seeders · {r.info.resolution || '?'} {r.info.source} {r.info.codec} · score {r.score}
            </div>
            {r.rejected.length > 0 && <div class="small reasons">{r.rejected.join(' · ')}</div>}
            <button class="small" onClick={() => grab(r)}>Grab</button>
          </div>
        ))}
        {data && !list.length && <p class="muted">No acceptable releases.</p>}
      </div>
    </div>
  );
}

// ------------------------------------------------------------ Activity

export function DownloadList({ items, reload }) {
  const remove = async (d) => {
    const block = confirm('Blocklist this release and search for another one?\n\nOK = blocklist and search again, Cancel = just remove');
    await api.del(`/downloads/${d.id}?blocklist=${block ? 1 : 0}&deleteFiles=1`);
    reload();
  };
  return (
    <div class="downloads">
      {items.map((d) => (
        <div class="download" key={d.id}>
          <div class="download-main">
            {d.mediaTitle && <a href={`#/media/${d.mediaId}`}><strong>{d.mediaTitle}</strong></a>}
            {d.season != null && <span class="muted"> S{String(d.season).padStart(2, '0')}{d.episodes.length === 1 ? `E${String(d.episodes[0]).padStart(2, '0')}` : ` (${d.episodes.length} ep)`}</span>}
            <div class="small release-title">{d.title}</div>
            <div class="muted small">{d.indexer} · {bytes(d.size)} · {d.status}{d.status === 'downloading' && d.eta ? ` · ${eta(d.eta)} left` : ''}{d.strikes ? ` · ${d.strikes} strike${d.strikes > 1 ? 's' : ''}` : ''}</div>
            {d.error && <div class="small reasons">{d.error}</div>}
            {(d.status === 'downloading' || d.status === 'queued') && <Progress value={d.progress} />}
          </div>
          {(d.status === 'downloading' || d.status === 'queued' || d.status === 'completed') && (
            <button class="small danger" onClick={() => remove(d)}>Remove</button>
          )}
        </div>
      ))}
    </div>
  );
}

export function Activity() {
  const { data, error, reload } = useFetch('/downloads', 5000);
  const isActive = (d) => d.status === 'downloading' || d.status === 'queued' || d.status === 'completed';
  const active = (data || []).filter(isActive);
  const done = (data || []).filter((d) => !isActive(d));
  return (
    <section>
      <Error error={error} />
      {!data && <Spinner />}
      <h2>Downloading</h2>
      {data && !active.length && <p class="muted">Nothing downloading.</p>}
      <DownloadList items={active} reload={reload} />
      <h2>History</h2>
      <DownloadList items={done.slice(0, 100)} reload={reload} />
    </section>
  );
}
