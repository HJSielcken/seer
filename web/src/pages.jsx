import { Fragment } from 'preact';
import { useState, useEffect } from 'preact/hooks';
import { api, img, bytes, eta, can } from './api.js';
import { History } from './more.jsx';
import { useFetch } from './hooks.js';
import { Badge, Card, Error, ExtLinks, Poster, Progress, Spinner } from './components.jsx';

// ------------------------------------------------------------ Discover

function hitCard(r, hideType) {
  return <Card key={r.type + r.tmdbId} href={`#/tmdb/${r.type}/${r.tmdbId}`} poster={r.posterPath} title={r.title}
    year={r.year} type={r.type} status={r.status} rating={r.voteAverage} hideType={hideType} />;
}

function Rows({ type }) {
  const { data, error } = useFetch(`/discover/home?type=${type}`);
  if (error) return <Error error={error} />;
  if (!data) return <Spinner />;
  return data.map((row) => (
    <div class="row-section" key={row.key}>
      <h2>{row.title}</h2>
      <div class="scroller">{row.results.map((r) => hitCard(r, true))}</div>
    </div>
  ));
}

export function Discover() {
  const [type, setType] = useState(localStorage.getItem('discoverType') || 'movie');
  const [q, setQ] = useState(sessionStorage.getItem('q') || '');
  const [term, setTerm] = useState(q.trim());
  useEffect(() => {
    const t = setTimeout(() => { setTerm(q.trim()); sessionStorage.setItem('q', q); }, 350);
    return () => clearTimeout(t);
  }, [q]);
  const pick = (t) => { setType(t); localStorage.setItem('discoverType', t); };
  const { data, error, loading } = useFetch(term ? `/discover/search?type=${type}&q=${encodeURIComponent(term)}` : null);
  return (
    <section>
      <div class="discover-bar">
        <div class="tabs seg">
          <button class={type === 'movie' ? 'on' : ''} onClick={() => pick('movie')}>Movies</button>
          <button class={type === 'tv' ? 'on' : ''} onClick={() => pick('tv')}>Series</button>
        </div>
        <input class="search" type="search" placeholder={type === 'tv' ? 'Search series…' : 'Search movies…'} value={q}
          onInput={(e) => setQ(e.currentTarget.value)} />
      </div>
      {term ? (
        <>
          <h2>Results for “{term}”</h2>
          <Error error={error} />
          {loading && !data && <Spinner />}
          <div class="grid">{data?.results?.map((r) => hitCard(r, true))}</div>
          {data && !data.results?.length && <p class="muted">Nothing found.</p>}
        </>
      ) : (
        <Rows type={type} />
      )}
    </section>
  );
}

// ------------------------------------------------------------ TMDB details + request

function People({ cast }) {
  if (!cast?.length) return null;
  return (
    <>
      <h3>Cast</h3>
      <div class="scroller people">
        {cast.map((c) => (
          <div class="person" key={c.name + c.character}>
            {c.profile_path ? <img src={img(c.profile_path, 'w185')} alt="" loading="lazy" /> : <div class="avatar">{c.name[0]}</div>}
            <div class="small"><strong>{c.name}</strong></div>
            <div class="muted small">{c.character}</div>
          </div>
        ))}
      </div>
    </>
  );
}

function Providers({ p }) {
  if (!p) return null;
  const groups = [['Stream', p.flatrate], ['Rent', p.rent], ['Buy', p.buy]].filter(([, l]) => l?.length);
  if (!groups.length) return null;
  return (
    <div class="providers">
      {groups.map(([label, list]) => (
        <div key={label} class="provider-group">
          <span class="muted small">{label}</span>
          {list.map((x) => <img key={x.provider_name} src={img(x.logo_path, 'w92')} title={x.provider_name} alt={x.provider_name} />)}
        </div>
      ))}
    </div>
  );
}

function Facts({ item, type }) {
  const r = item.rich || {};
  const facts = [
    item.vote_average ? `★ ${item.vote_average.toFixed(1)} (${item.vote_count})` : null,
    r.certification,
    item.runtime ? `${Math.floor(item.runtime / 60)}h ${item.runtime % 60}m` : null,
    item.episode_run_time?.[0] ? `${item.episode_run_time[0]} min/ep` : null,
    item.number_of_seasons ? `${item.number_of_seasons} seasons · ${item.number_of_episodes} episodes` : null,
    item.status,
    item.networks?.map((n) => n.name).join(', '),
    r.directors?.length ? `Director: ${r.directors.join(', ')}` : null,
    item.original_language && item.original_language !== 'en' ? `Language: ${item.original_language}` : null,
  ].filter(Boolean);
  return (
    <>
      <p class="facts">{facts.map((f) => <span key={f}>{f}</span>)}</p>
      {item.genres?.length > 0 && <p class="genres">{item.genres.map((g) => <span class="chip" key={g.name}>{g.name}</span>)}</p>}
      {type === 'movie' && item.release_date && (
        <p class="muted small">Released {item.release_date}{item.digitalRelease ? ` · digital/physical ${item.digitalRelease}` : ''}</p>
      )}
      {item.next_episode_to_air && (
        <p class="muted small">Next: S{item.next_episode_to_air.season_number}E{item.next_episode_to_air.episode_number} on {item.next_episode_to_air.air_date}</p>
      )}
    </>
  );
}

export function Details({ type, id }) {
  const { data, error, reload } = useFetch(`/tmdb/${type}/${id}`);
  const [busy, setBusy] = useState(false);
  const [reqErr, setReqErr] = useState(null);
  const [seasons, setSeasons] = useState(null);
  const [trailer, setTrailer] = useState(false);

  if (error) return <Error error={error} />;
  if (!data) return <Spinner />;
  const item = data.movie || data.show;
  const r = item.rich || {};
  const lib = data.library;
  const title = item.title || item.name;
  const year = (item.release_date || item.first_air_date || '').slice(0, 4);
  const regular = (item.seasons || []).filter((s) => s.season_number > 0);
  const picked = seasons ?? regular.map((s) => s.season_number);
  const monitoredSeasons = new Set((lib?.episodes || []).filter((e) => e.monitored).map((e) => e.season));
  const links = lib?.media.links || {
    tmdb: `https://www.themoviedb.org/${type}/${id}`,
    imdb: (item.imdb_id || item.external_ids?.imdb_id) ? `https://www.imdb.com/title/${item.imdb_id || item.external_ids.imdb_id}/` : null,
  };

  const run = async (fn) => {
    setBusy(true); setReqErr(null);
    try { await fn(); await reload(); } catch (e) { setReqErr(e); }
    setBusy(false);
  };
  const [reqMsg, setReqMsg] = useState('');
  const request = () => run(async () => {
    const res = await api.post('/requests', { type, tmdbId: Number(id), seasons: type === 'tv' ? picked : [] });
    setReqMsg(can('auto_approve') || res?.media?.monitored ? 'Requested. seer is searching for it.' : 'Requested. An admin will approve it soon.');
  });
  const addOnly = () => run(() => api.post('/library', { type, tmdbId: Number(id) }));
  const toggle = (n) => setSeasons(picked.includes(n) ? picked.filter((x) => x !== n) : [...picked, n].sort((a, b) => a - b));

  return (
    <section class="details">
      {item.backdrop_path && <div class="backdrop" style={{ backgroundImage: `url(${img(item.backdrop_path, 'w1280')})` }} />}
      <div class="details-head">
        <Poster path={item.poster_path} title={title} />
        <div>
          <h1>{title} <span class="muted">{year}</span></h1>
          {item.tagline && <p class="tagline">{item.tagline}</p>}
          <Facts item={item} type={type} />
          {lib && <p><Badge status={lib.media.status} /> <a href={`#/media/${lib.media.id}`}>Open in library →</a></p>}
          <ExtLinks links={links} />
          <p>{item.overview}</p>
          <Providers p={r.providers} />
          <div class="actions">
            {can('request') && !(type === 'movie' && lib?.media.monitored) && (
              <button class="primary" disabled={busy || (type === 'tv' && !picked.length)} onClick={request}>
                {busy ? 'Working…' : type === 'tv' ? `Request ${picked.length} season${picked.length === 1 ? '' : 's'}` : 'Request'}
              </button>
            )}
            {!lib && can('manage_library') && <button disabled={busy} onClick={addOnly} title="Track it without searching or downloading">+ Add to library</button>}
            {r.trailer && <button onClick={() => setTrailer(!trailer)}>▶ Trailer</button>}
          </div>
          <Error error={reqErr} />
          {reqMsg && <p class="muted">{reqMsg}</p>}
        </div>
      </div>
      {trailer && r.trailer && (
        <div class="trailer"><iframe src={`https://www.youtube-nocookie.com/embed/${r.trailer}?autoplay=1`} allow="autoplay; encrypted-media" allowFullScreen /></div>
      )}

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

      <People cast={r.cast} />
      {r.recommendations?.length > 0 && (
        <><h3>Recommended</h3><div class="scroller">{r.recommendations.map((x) => hitCard({ ...x, type: x.type || type }, true))}</div></>
      )}
      {r.similar?.length > 0 && (
        <><h3>Similar</h3><div class="scroller">{r.similar.map((x) => hitCard({ ...x, type: x.type || type }, true))}</div></>
      )}
    </section>
  );
}

// ------------------------------------------------------------ Library

export function Library() {
  const { data, error } = useFetch('/library', 15000);
  const [filter, setFilter] = useState('all');
  const [view, setView] = useState(localStorage.getItem('libraryView') || 'grid');
  const [q, setQ] = useState('');
  const pickView = (v) => { setView(v); localStorage.setItem('libraryView', v); };
  const items = (data || []).filter((m) =>
    (filter === 'all' ? true : filter === 'movie' || filter === 'tv' ? m.type === filter : m.status === filter) &&
    (!q || m.title.toLowerCase().includes(q.toLowerCase())));
  return (
    <section>
      <div class="tabs">
        {[['all', 'All'], ['movie', 'Movies'], ['tv', 'Series'], ['wanted', 'Missing'], ['downloading', 'Downloading']].map(([k, l]) => (
          <button key={k} class={filter === k ? 'on' : ''} onClick={() => setFilter(k)}>{l}</button>
        ))}
        <span class="spacer" />
        <button class={view === 'grid' ? 'on' : ''} onClick={() => pickView('grid')} title="Posters">▦</button>
        <button class={view === 'list' ? 'on' : ''} onClick={() => pickView('list')} title="List">☰</button>
      </div>
      <input class="search" type="search" placeholder="Filter library…" value={q} onInput={(e) => setQ(e.currentTarget.value)} />
      <Error error={error} />
      {!data && <Spinner />}
      {view === 'grid' ? (
        <div class="grid">
          {items.map((m) => (
            <Card key={m.id} href={`#/media/${m.id}`} poster={m.posterPath} title={m.title} year={m.year} type={m.type}
              status={m.status} />
          ))}
        </div>
      ) : (
        <table class="list">
          <thead><tr><th /><th>Title</th><th>Type</th><th>Status</th><th>Episodes</th><th>Added</th><th>Links</th></tr></thead>
          <tbody>
            {items.map((m) => (
              <tr key={m.id}>
                <td>{m.posterPath && <img class="thumb" src={img(m.posterPath, 'w92')} alt="" />}</td>
                <td><a href={`#/media/${m.id}`}><strong>{m.title}</strong></a> <span class="muted">{m.year || ''}</span></td>
                <td>{m.type === 'tv' ? 'Series' : 'Movie'}</td>
                <td><Badge status={m.status} />{!m.monitored && <span class="muted small"> unmonitored</span>}</td>
                <td>{m.type === 'tv' ? `${m.episodeFiles}/${m.episodeCount}` : ''}</td>
                <td class="muted nowrap">{m.addedAt?.slice(0, 10)}</td>
                <td class="nowrap">
                  {m.links?.jellyfin && <a href={m.links.jellyfin} target="_blank" rel="noreferrer">Jellyfin</a>}{' '}
                  <a href={m.links?.tmdb} target="_blank" rel="noreferrer">TMDB</a>{' '}
                  {m.links?.imdb && <a href={m.links.imdb} target="_blank" rel="noreferrer">IMDb</a>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {data && !items.length && <p class="muted">Nothing here yet. Find something on Discover.</p>}
    </section>
  );
}

// ------------------------------------------------------------ Library item

export function Media({ id }) {
  const { data, error, reload } = useFetch(`/media/${id}`, 5000);
  const [manual, setManual] = useState(null); // {season, episode}
  const [showFiles, setShowFiles] = useState(false);
  const [open, setOpen] = useState({});
  const [msg, setMsg] = useState('');

  if (error) return <Error error={error} />;
  if (!data) return <Spinner />;
  const { media: m, episodes, downloads, files = [] } = data;
  const seasons = [...new Set(episodes.map((e) => e.season))].sort((a, b) => (a === 0) - (b === 0) || a - b);
  const today = new Date().toISOString().slice(0, 10);
  const isActive = (d) => d.status === 'downloading' || d.status === 'queued' || d.status === 'completed';
  const activeDls = downloads.filter(isActive);
  const pastDls = downloads.filter((d) => !isActive(d));
  const busyDl = activeDls.length > 0;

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
          <ExtLinks links={m.links} />
          <p class="clamp">{m.overview}</p>
          {can('manage_library') && <div class="actions">
            <button class={busyDl ? '' : 'primary'} onClick={search}
              title={busyDl ? 'A download is already running; this searches for anything still missing' : ''}>Search now</button>
            {m.type === 'movie' && <button onClick={() => setManual({ season: 0, episode: 0 })}>Manual search</button>}
            <button onClick={monitor}>{m.monitored ? 'Unmonitor' : 'Monitor'}</button>
            <a class="button" href={`#/tmdb/${m.type}/${m.tmdbId}`}>{m.type === 'tv' ? 'Request seasons' : 'TMDB info'}</a>
            <button class="danger" onClick={remove}>Remove</button>
          </div>}
          {msg && <p class="muted">{msg}</p>}
        </div>
      </div>

      {manual && <Releases mediaId={id} {...manual} onClose={() => setManual(null)} onGrab={() => { setManual(null); reload(); }} />}

      {m.type === 'tv' && seasons.map((sn) => {
        const eps = episodes.filter((e) => e.season === sn);
        const aired = eps.filter((e) => e.airDate && e.airDate <= today);
        const have = eps.filter((e) => e.hasFile).length;
        const monitored = eps.some((e) => e.monitored);
        const isOpen = open[sn] ?? false;
        const dlEps = new Set(downloads
          .filter((d) => d.season === sn && ['queued', 'downloading', 'completed'].includes(d.status))
          .flatMap((d) => d.episodes));
        const epState = (e) => {
          if (e.hasFile) return ['have', 'Downloaded'];
          if (dlEps.has(e.episode)) return ['downloading', 'Downloading'];
          if (!e.airDate || e.airDate > today) return ['future', e.airDate ? 'Unaired' : 'TBA'];
          return e.monitored ? ['missing', 'Missing'] : ['skipped', 'Not monitored'];
        };
        const pct = aired.length ? Math.round((have / aired.length) * 100) : 0;
        return (
          <div class={`season ${isOpen ? 'open' : ''}`} key={sn}>
            <div class="season-head" onClick={() => setOpen({ ...open, [sn]: !isOpen })}>
              <span class="caret">{isOpen ? '▾' : '▸'}</span>
              <div class="season-title">
                <strong>{sn === 0 ? 'Specials' : `Season ${sn}`}</strong>
                <span class="muted small">
                  {have}/{eps.length} episodes{aired.length < eps.length ? ` · ${eps.length - aired.length} unaired` : ''}
                  {monitored ? ' · monitored' : ''}
                </span>
              </div>
              <div class={`season-bar ${have === eps.length && eps.length ? 'full' : ''}`}><div style={{ width: `${pct}%` }} /></div>
              {can('manage_library') && <button class="small ghost" title="Search for this season" onClick={(e) => { e.stopPropagation(); setManual({ season: sn, episode: 0 }); }}>Search</button>}
            </div>
            {isOpen && (
              <div class="episodes">
                {eps.map((e) => {
                  const [cls, label] = epState(e);
                  return (
                    <div class={`ep ${cls}`} key={e.id}>
                      <span class="ep-num">{String(e.episode).padStart(2, '0')}</span>
                      <div class="ep-main">
                        <div class="ep-title">{e.title || `Episode ${e.episode}`}</div>
                        <div class="muted small">{e.airDate || 'No air date'}</div>
                      </div>
                      <span class={`pill ${cls}`}>{label}</span>
{can('manage_library') && (<button class="icon ghost" title="Search for this episode" onClick={() => setManual({ season: sn, episode: e.episode })}>
                        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><circle cx="11" cy="11" r="7" /><path d="m20 20-3.5-3.5" /></svg>
                      </button>)}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        );
      })}

      {files.length > 0 && (
        <>
          <h3 class="expander" onClick={() => setShowFiles(!showFiles)}>
            <span class="caret">{showFiles ? '▾' : '▸'}</span> Files ({files.length})
          </h3>
          {showFiles && (
            <div class="files">
              {files.map((f) => <FileRow key={f.id} f={f} reload={reload} />)}
            </div>
          )}
        </>
      )}

      {can('manage_downloads') && activeDls.length > 0 && (
        <>
          <h3>Downloading</h3>
          <DownloadList items={activeDls} reload={reload} compact />
        </>
      )}
      {can('manage_downloads') && pastDls.length > 0 && (
        <details class="past">
          <summary>Earlier downloads ({pastDls.length})</summary>
          <DownloadList items={pastDls} reload={reload} compact />
        </details>
      )}
      <h3>History</h3>
      <History mediaId={id} />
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
        {can('manage_library') && <button class="small" disabled={busy} onClick={run} title="Check this file now: built-in tracks and .srt files count; missing languages are downloaded from OpenSubtitles (needs an API key)">{busy ? 'Looking…' : 'Find subtitles'}</button>}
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

const speed = (b) => (b ? `${bytes(b)}/s` : '0 B/s');
const stateLabels = {
  downloading: 'Downloading', forcedDL: 'Forced', metaDL: 'Fetching metadata', forcedMetaDL: 'Fetching metadata',
  stalledDL: 'Stalled', queuedDL: 'Queued', pausedDL: 'Paused', stoppedDL: 'Paused', checkingDL: 'Checking',
  checkingResumeData: 'Checking', moving: 'Moving', uploading: 'Seeding', stalledUP: 'Seeding', pausedUP: 'Done',
  stoppedUP: 'Done', queuedUP: 'Done', forcedUP: 'Seeding', error: 'Error', missingFiles: 'Missing files',
};

const kindLabels = { video: 'video', sample: 'sample, skipped', subtitle: 'subtitle', blocked: 'blocked', other: 'not imported' };

function TorrentDetails({ d }) {
  const live = d.status === 'downloading' || d.status === 'queued' || d.status === 'completed';
  const [showFiles, setShowFiles] = useState(false);
  const { data, error } = useFetch(live && showFiles ? `/downloads/${d.id}/files` : null, live && showFiles ? 3000 : 0);
  const t = d.live;
  const info = [
    ['Status in seer', d.status],
    t && ['qBittorrent state', `${stateLabels[t.state] || t.state} (${t.state})`],
    ['Info hash', d.infoHash + (d.clientHash ? ` (qBittorrent id ${d.clientHash})` : '')],
    ['Indexer', d.indexer],
    ['Score', d.score],
    ['Save path', d.savePath || t?.save_path],
    ['Content path', d.contentPath || t?.content_path],
    t && ['Downloaded', `${bytes(t.downloaded)} of ${bytes(t.size)}`],
    t && ['Ratio', t.ratio?.toFixed(2)],
    t && ['Category', t.category],
    ['Added', d.addedAt?.replace('T', ' ').slice(0, 19)],
    ['Updated', d.updatedAt?.replace('T', ' ').slice(0, 19)],
    d.strikes ? ['Strikes', d.strikes] : null,
    d.error ? ['Last error', d.error] : null,
  ].filter((x) => x && x[1] !== undefined && x[1] !== '');
  return (
    <div class="torrent-details">
      <dl>{info.map(([k, v]) => <Fragment key={k}><dt>{k}</dt><dd>{String(v)}</dd></Fragment>)}</dl>
      {live && <h4 class="expander" onClick={() => setShowFiles(!showFiles)}><span class="caret">{showFiles ? '▾' : '▸'}</span> Files{data ? ` (${data.length})` : ''}</h4>}
      {showFiles && !data && !error && <Spinner />}
      {showFiles && error && <div class="muted small">Files unavailable: {error.message}</div>}
      {showFiles && data && !data.length && <div class="muted small">No file list yet (fetching metadata).</div>}
      {showFiles && data?.map((f) => (
        <div class={`tfile ${f.kind} ${f.priority === 0 ? 'skipped' : ''}`} key={f.name}>
          <div class="tfile-name small">{f.name}</div>
          <div class="muted small stats">
            <span>{bytes(f.size)}</span>
            <span>{Math.floor(f.progress * 100)}%</span>
            <span class={`kind ${f.kind}`}>{kindLabels[f.kind]}</span>
            {f.priority === 0 && <span>not downloading</span>}
            {f.availability >= 0 && f.progress < 1 && <span>availability {f.availability.toFixed(2)}</span>}
          </div>
          <Progress value={f.progress} />
        </div>
      ))}
    </div>
  );
}

export function DownloadList({ items, reload, compact }) {
  const [busy, setBusy] = useState(null);
  const [open, setOpen] = useState({});
  const toggle = (id) => setOpen({ ...open, [id]: !open[id] });
  const act = async (d, action) => {
    setBusy(d.id + action);
    try { await api.post(`/downloads/${d.id}/${action}`); } catch (e) { alert(e.message); }
    setBusy(null);
    reload();
  };
  const remove = async (d) => {
    const block = confirm('Blocklist this release and search for another one?\n\nOK = blocklist and search again, Cancel = just remove');
    await api.del(`/downloads/${d.id}?blocklist=${block ? 1 : 0}&deleteFiles=1`);
    reload();
  };
  const forget = async (d) => { await api.del(`/downloads/${d.id}?forget=1`); reload(); };
  const ep = (d) => d.season != null
    ? ` S${String(d.season).padStart(2, '0')}${d.episodes.length === 1 ? `E${String(d.episodes[0]).padStart(2, '0')}` : ` (${d.episodes.length} ep)`}`
    : '';
  return (
    <div class="downloads">
      {items.map((d) => {
        const t = d.live;
        const active = d.status === 'downloading' || d.status === 'queued';
        const paused = t && /^(paused|stopped)/.test(t.state);
        const state = t ? stateLabels[t.state] || t.state : d.status;
        return (
          <div class="download" key={d.id}>
            {!compact && d.posterPath && <img class="thumb" src={img(d.posterPath, 'w92')} alt="" />}
            <div class="download-main">
              {!compact && d.mediaTitle && <a href={`#/media/${d.mediaId}`}><strong>{d.mediaTitle}</strong></a>}
              <span class="muted">{ep(d)}</span>
              <div class="small release-title expander" onClick={() => toggle(d.id)}>
                <span class="caret">{open[d.id] ? '▾' : '▸'}</span> {d.title}
              </div>
              <div class="muted small stats">
                <span class={`state ${t?.state || d.status}`}>{active || d.status === 'completed' ? state : d.status}</span>
                <span>{bytes(d.size)}</span>
                {t && active && <span>↓ {speed(t.dlspeed)}</span>}
                {t && active && t.upspeed > 0 && <span>↑ {speed(t.upspeed)}</span>}
                {t && active && <span>{t.num_seeds} seeds · {t.num_leechs} peers</span>}
                {active && d.eta ? <span>{eta(d.eta)} left</span> : null}
                {t?.force_start && <span>forced</span>}
                {d.strikes ? <span class="reasons">{d.strikes} strike{d.strikes > 1 ? 's' : ''}</span> : null}
                <span>{d.indexer}</span>
              </div>
              {d.error && <div class="small reasons">{d.error}</div>}
              {active && <Progress value={d.progress} />}
              {(active || d.status === 'completed') && (
                <div class="controls">
                  {active && (paused
                    ? <button class="small" disabled={busy} onClick={() => act(d, 'resume')}>▶ Resume</button>
                    : <button class="small" disabled={busy} onClick={() => act(d, 'pause')}>⏸ Pause</button>)}
                  {active && (t?.force_start
                    ? <button class="small" disabled={busy} onClick={() => act(d, 'unforce')}>Unforce</button>
                    : <button class="small" disabled={busy} onClick={() => act(d, 'force')} title="Ignore qBittorrent's queue limits">⏩ Force start</button>)}
                  {active && <button class="small" disabled={busy} onClick={() => act(d, 'top')}>⤒ Top of queue</button>}
                  {active && <button class="small" disabled={busy} onClick={() => act(d, 'reannounce')} title="Ask trackers for more peers">↻ Reannounce</button>}
                  <button class="small" disabled={busy} onClick={() => act(d, 'recheck')}>✓ Recheck</button>
                  {d.status === 'completed' && <button class="small" disabled={busy} onClick={() => act(d, 'import')}>Import now</button>}
                  <button class="small danger" onClick={() => remove(d)}>✕ Remove</button>
                </div>
              )}
              {!(active || d.status === 'completed') && (
                <div class="controls">
                  <button class="small" onClick={() => forget(d)} title="Remove this entry from the list">✕ Remove entry</button>
                </div>
              )}
              {open[d.id] && <TorrentDetails d={d} />}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function Activity() {
  const { data, error, reload } = useFetch('/downloads', 3000);
  const { data: tr } = useFetch('/transfer', 3000);
  const isActive = (d) => d.status === 'downloading' || d.status === 'queued' || d.status === 'completed';
  const active = (data || []).filter(isActive);
  const done = (data || []).filter((d) => !isActive(d));
  return (
    <section>
      <Error error={error} />
      {!data && <Spinner />}
      {tr && tr.connection_status && (
        <div class="transfer muted small">
          <span>↓ {speed(tr.dl_info_speed)}{tr.dl_rate_limit ? ` (limit ${speed(tr.dl_rate_limit)})` : ''}</span>
          <span>↑ {speed(tr.up_info_speed)}{tr.up_rate_limit ? ` (limit ${speed(tr.up_rate_limit)})` : ''}</span>
          <span>qBittorrent {tr.connection_status}</span>
        </div>
      )}
      <h2>Downloading</h2>
      {data && !active.length && <p class="muted">Nothing downloading.</p>}
      <DownloadList items={active} reload={reload} />
      <h2>History</h2>
      <History />
      {done.length > 0 && (
        <details class="past">
          <summary>Finished, failed and removed downloads ({done.length})</summary>
          <DownloadList items={done.slice(0, 100)} reload={reload} />
        </details>
      )}
    </section>
  );
}
