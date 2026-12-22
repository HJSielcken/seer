// Title pages: Details (anything on TMDB) and Media (what is in the library).
import { useState } from 'preact/hooks';
import { api, img, bytes, can } from './api.js';
import { clearCache, useFetch, useWide } from './hooks.js';
import { Badge, Check, Drawer, Error, ExtLinks, HitCard, Poster, QualitySelect, Skeleton, Spinner } from './components.jsx';
import { useCommands } from './commands.js';
import { ask, Modal, toast } from './dialog.jsx';
import { DownloadList } from './activity.jsx';
import { History } from './more.jsx';
import { Icon } from './icons.jsx';
import { ManageFiles } from './files.jsx';
import { SubtitleView } from './subtitle.jsx';
import { MonitorSeries, regularSeasons, RequestSeries, SeasonList, searchesFor } from './monitor.jsx';
import { useMyRequests, WithdrawButtons } from './withdraw.jsx';
import { ago, day, epCode, finish, finishAt, isLive, languageName, plural, today } from './format.js';

const newTab = (href) => () => window.open(href, '_blank', 'noreferrer');

// TitlePage is a movie or series: picture, poster and heading, then the rest.
// With side, the facts stand in a column on the right that stays in view.
function TitlePage({ poster, backdrop, title, year, head, side, children }) {
  return (
    <section class="full">
      {backdrop && <img class="backdrop" src={img(backdrop, 'w1280')} alt="" />}
      <div class={side ? 'with-side' : ''}>
        <div class="main-col">
          <div class={`hero ${backdrop ? 'over' : ''}`}>
            <Poster path={poster} title={title} />
            <div class="hero-main">
              <h1>{title} {year && <span class="year">{year}</span>}</h1>
              {head}
            </div>
          </div>
          {children}
        </div>
        {side && <aside class="side-col info" aria-label={`About ${title}`}>{side}</aside>}
      </div>
    </section>
  );
}

// ------------------------------------------------------------ TMDB details + request

function People({ cast }) {
  if (!cast?.length) return null;
  return (
    <>
      <h2>Cast</h2>
      <div class="scroller people">
        {cast.map((c) => (
          <div class="person" key={c.name + c.character}>
            {c.profile_path ? <img src={img(c.profile_path, 'w185')} alt="" loading="lazy" /> : <div class="initial" aria-hidden="true">{c.name[0]}</div>}
            <strong class="small">{c.name}</strong>
            <span class="muted small">{c.character}</span>
          </div>
        ))}
      </div>
    </>
  );
}

// Providers lists where a title can be streamed. Renting and buying are left out.
function Providers({ p }) {
  if (!p?.flatrate?.length) return null;
  return (
    <div class="providers">
      <span class="small">Stream</span>
      {p.flatrate.map((x) => <img key={x.provider_name} src={img(x.logo_path, 'w92')} title={x.provider_name} alt={x.provider_name} />)}
    </div>
  );
}

// ReleaseDates lists when a movie is in cinemas, online and on disc.
function ReleaseDates({ cinema, digital, physical }) {
  return (
    <dl class="dates">
      {[['In cinemas', cinema], ['Digital', digital], ['Blu-ray or DVD', physical]].map(([name, date]) => (
        <div key={name}><dt>{name}</dt><dd class={date ? '' : 'muted'}>{date ? day(date) : 'No date yet'}</dd></div>
      ))}
    </dl>
  );
}

function Facts({ item, type }) {
  const r = item.rich || {};
  const next = item.next_episode_to_air;
  const facts = [
    item.vote_average ? `★ ${item.vote_average.toFixed(1)} (${item.vote_count})` : null,
    r.certification,
    item.runtime ? `${Math.floor(item.runtime / 60)} h ${item.runtime % 60} min` : null,
    item.episode_run_time?.[0] ? `${item.episode_run_time[0]} min an episode` : null,
    item.number_of_seasons ? `${plural(item.number_of_seasons, 'season')}, ${plural(item.number_of_episodes, 'episode')}` : null,
    item.status,
    item.networks?.map((n) => n.name).join(', '),
    r.directors?.length ? `Directed by ${r.directors.join(', ')}` : null,
    item.original_language && item.original_language !== 'en' ? `Language: ${item.original_language}` : null,
  ].filter(Boolean);
  return (
    <>
      <p class="facts">{facts.map((f) => <span key={f}>{f}</span>)}</p>
      {item.genres?.length > 0 && <p class="genres">{item.genres.map((g) => <span class="tag" key={g.name}>{g.name}</span>)}</p>}
      {type === 'movie' && <ReleaseDates cinema={item.release_date} digital={item.digitalRelease} physical={item.physicalRelease} />}
      {next && <p>Next episode: {epCode(next.season_number, next.episode_number)} on {day(next.air_date)}.</p>}
    </>
  );
}

export function Details({ type, id }) {
  const { data, error, reload } = useFetch(`/tmdb/${type}/${id}`, 30000);
  const [busy, setBusy] = useState(false);
  const [reqErr, setReqErr] = useState(null);
  const [reqMsg, setReqMsg] = useState('');
  const [requesting, setRequesting] = useState(false); // choosing what of a series
  const [trailer, setTrailer] = useState(false);
  const wide = useWide();

  const item = data?.movie || data?.show;
  const r = item?.rich || {};
  const lib = data?.library;
  const title = item?.title || item?.name;
  const regular = regularSeasons(item);
  const [mine, reloadMine] = useMyRequests(type, id);
  const canRequest = can('request') && !(type === 'movie' && (lib?.media.monitored || mine.length > 0));

  const run = async (fn) => {
    setBusy(true); setReqErr(null);
    try { await fn(); await Promise.all([reload(), reloadMine()]); } catch (e) { setReqErr(e); }
    setBusy(false);
  };
  // A series first asks what to request of it.
  const request = type === 'tv' ? () => setRequesting(true) : () => run(async () => {
    const res = await api.post('/requests', { type, tmdbId: Number(id), seasons: [] });
    setReqMsg(can('auto_approve') || res?.monitored ? 'Requested. seer is searching for it.' : 'Requested. An admin will approve it soon.');
  });
  const addOnly = () => run(() => api.post('/library', { type, tmdbId: Number(id) }));

  useCommands(item ? [
    canRequest && { label: `Request ${title}`, icon: 'plus', run: request },
    !lib && can('manage_library') && { label: 'Add to library without searching', icon: 'library', run: addOnly },
    r.trailer && { label: trailer ? 'Close the trailer' : 'Play the trailer', icon: 'play', run: () => setTrailer(!trailer) },
    lib && { label: 'Open in library', icon: 'library', run: () => { location.hash = `#/media/${lib.media.id}`; } },
  ] : []);

  if (error && !data) return <Error error={error} />;
  if (!data) return <Skeleton kind="title" />;
  const imdb = item.imdb_id || item.external_ids?.imdb_id;
  const links = lib?.media.links || {
    tmdb: `https://www.themoviedb.org/${type}/${id}`,
    imdb: imdb ? `https://www.imdb.com/title/${imdb}/` : null,
  };
  const facts = <Facts item={item} type={type} />;

  return (
    <TitlePage poster={item.poster_path} backdrop={item.backdrop_path} title={title} year={(item.release_date || item.first_air_date || '').slice(0, 4)}
      side={wide && <>{facts}<Providers p={r.providers} /><div class="actions"><ExtLinks links={links} /></div></>}
      head={<>
        {item.tagline && <p class="tagline">{item.tagline}</p>}
        {!wide && facts}
        {lib && <p class="inline"><Badge status={lib.media.status} /><a href={`#/media/${lib.media.id}`}>Open in library</a></p>}
        <p class="overview">{item.overview}</p>
        <div class="actions">
          {canRequest && (
            <button class="primary" disabled={busy} onClick={request}>
              <Icon name="plus" size={16} />{busy ? 'Working…' : 'Request'}
            </button>
          )}
          <WithdrawButtons requests={mine} onDone={() => { setReqMsg(''); reload(); reloadMine(); }} />
          {!lib && can('manage_library') && <button disabled={busy} onClick={addOnly} title="Track it without searching or downloading">Add to library</button>}
          {r.trailer && <button aria-expanded={trailer} onClick={() => setTrailer(!trailer)}><Icon name={trailer ? 'x' : 'play'} size={16} />Trailer</button>}
          {!wide && <ExtLinks links={links} />}
        </div>
        <Error error={reqErr} />
        {reqMsg && <p class="notice" role="status">{reqMsg}</p>}
        {!wide && <Providers p={r.providers} />}
      </>}>
      {trailer && r.trailer && (
        <div class="trailer"><iframe title={`Trailer of ${title}`} src={`https://www.youtube-nocookie.com/embed/${r.trailer}?autoplay=1`} allow="autoplay; encrypted-media" allowFullScreen /></div>
      )}

      {type === 'tv' && regular.length > 0 && <><h2>Seasons</h2><SeasonList seasons={regular} episodes={lib?.episodes} /></>}
      {requesting && <RequestSeries tmdbId={id} title={title} onClose={() => setRequesting(false)} onDone={async (msg) => { await Promise.all([reload(), reloadMine()]); setReqMsg(msg); setRequesting(false); }} />}

      <People cast={r.cast} />
      {[['Recommended', r.recommendations], ['Similar', r.similar]].map(([h, list]) => list?.length > 0 && (
        <div key={h}><h2>{h}</h2><div class="scroller">{list.map((x) => <HitCard key={x.tmdbId} r={{ ...x, type: x.type || type }} />)}</div></div>
      ))}
    </TitlePage>
  );
}

// ------------------------------------------------------------ Library item

const epLabels = { have: 'Ready', downloading: 'Downloading', future: 'Not out yet', tba: 'No date yet', missing: 'Missing', skipped: 'Not monitored' };

// summary says in a sentence or two what you have and what happens next.
function summary(m, states, active, releases) {
  const next = active.map(finish).filter(Boolean).sort((a, b) => a - b)[0];
  const when = next ? ` It should be ready ${finishAt(next)}.` : '';
  if (m.type === 'movie') {
    if (active.length) return `Downloading now.${when}`;
    if (m.status === 'available') return 'Ready to watch.';
    if (m.monitored && releases?.searchFrom) {
      return `Not available at home yet. seer starts looking on ${day(releases.searchFrom)}${releases.estimated ? ', or earlier if a digital or disc date is announced' : ''}.`;
    }
    return m.monitored ? 'Not here yet. seer keeps looking for it.' : 'Not monitored, so seer is not looking for it.';
  }
  const n = (s) => states.filter((x) => x === s).length;
  return [
    m.episodeCount ? `You have ${m.episodeFiles} of ${plural(m.episodeCount, 'episode')}.` : 'No episodes yet.',
    n('downloading') ? `${n('downloading')} downloading${next ? `, the first ready ${finishAt(next)}` : ''}.` : null,
    n('missing') ? `seer is looking for ${n('missing')} more.` : null,
    n('future') ? `${n('future')} not out yet.` : null,
    m.monitored && m.newEpisodes === 'episodes' && !n('missing') ? 'seer gets new episodes when they air.' : null,
    m.monitored ? null : 'This series is not monitored, so seer is not looking for anything.',
  ].filter(Boolean).join(' ');
}

export function Media({ id }) {
  const { data, error, reload } = useFetch(`/media/${id}`, 5000);
  const [manual, setManual] = useState(null); // {season, episode}
  const [showFiles, setShowFiles] = useState(false);
  const [managing, setManaging] = useState(false);
  const [choosing, setChoosing] = useState(false); // what to monitor of a series
  const [showPast, setShowPast] = useState(false);
  const [open, setOpen] = useState({});
  const m = data?.media;
  const wide = useWide();
  const manage = can('manage_library');

  const search = async () => { try { await api.post(`/media/${id}/search`); toast('Searching in the background.'); setTimeout(reload, 5000); } catch (e) { toast(e.message, true); } };
  const monitor = async () => {
    if (m.type === 'tv' && !m.monitored) { setChoosing(true); return; }
    try {
      await api.patch(`/media/${id}`, { monitored: !m.monitored });
      await reload();
      toast(m.monitored ? `seer no longer looks for ${m.title}.`
        : m.status === 'available' ? `${m.title} is monitored.`
        : releases?.searchFrom ? `seer starts looking for ${m.title} on ${day(releases.searchFrom)}.` : `seer is looking for ${m.title}.`);
    } catch (e) { toast(e.message, true); }
  };
  const monitorSeries = async (choice) => {
    const n = searchesFor(data.episodes, choice);
    try {
      await api.patch(`/media/${id}`, choice === 'before' ? { monitored: true } : { monitored: true, monitor: choice });
      await reload();
      setChoosing(false);
      toast(n ? `seer is looking for ${plural(n, 'episode')} of ${m.title}.` : `${m.title} is monitored.`);
    } catch (e) { toast(e.message, true); }
  };
  const monitorSeason = async (sn, name, monitored) => {
    try {
      await api.patch(`/media/${id}/seasons/${sn}`, { monitored });
      await reload();
      toast(monitored ? `${name} is monitored.` : `seer no longer looks for ${name}.`);
    } catch (e) { toast(e.message, true); }
  };
  const setQuality = async (resolutions) => { try { await api.patch(`/media/${id}`, { resolutions }); await reload(); toast('Quality saved.'); } catch (e) { toast(e.message, true); } };
  const remove = async () => {
    if (!await ask({ title: `Remove ${m.title} from seer?`, text: 'Files on disk are not touched.', options: [{ label: 'Remove', value: true, kind: 'danger' }] })) return;
    try { await api.del(`/media/${id}`); clearCache(); location.hash = '#/library'; } catch (e) { toast(e.message, true); }
  };
  // Asking for a season (or an unmonitored movie) from here: with auto-approve
  // it starts right away, otherwise it waits for approval.
  const { data: waiting, reload: reloadWaiting } = useFetch(can('request') ? '/requests?status=pending' : null, 15000);
  const [own, reloadOwn] = useMyRequests(m?.type, m?.tmdbId);
  const mine = (waiting || []).filter((r) => r.mediaId === Number(id));
  const isWaiting = (sn) => mine.some((r) => sn == null || (!r.seasons?.length && ['', 'all'].includes(r.monitor)) || r.seasons?.includes(sn));
  const [asking, setAsking] = useState(false);
  const get = async (seasons, what) => {
    setAsking(true);
    try {
      await api.post('/requests', { type: m.type, tmdbId: m.tmdbId, seasons });
      toast(can('auto_approve') ? `seer is looking for ${what}.` : `${what} requested. It waits for approval.`);
      await Promise.all([reload(), reloadWaiting(), reloadOwn()]);
    } catch (e) { toast(e.message, true); }
    setAsking(false);
  };
  const getLabel = can('auto_approve') ? 'Monitor' : 'Request';
  const pick = (season, episode) => setManual({ season, episode });

  const { episodes = [], downloads = [], files = [], subtitleLanguages = [], canFindSubtitles, releases } = data || {};
  const seasons = [...new Set(episodes.map((e) => e.season))].sort((a, b) => (a === 0) - (b === 0) || a - b);
  const now = today();
  const active = downloads.filter(isLive);
  const past = downloads.filter((d) => !isLive(d));
  const downloading = new Set(active.flatMap((d) => (d.episodes || []).map((e) => `${d.season}/${e}`)));
  const epState = (e) => {
    if (e.hasFile) return 'have';
    if (downloading.has(`${e.season}/${e.episode}`)) return 'downloading';
    if (!e.airDate) return 'tba';
    if (e.airDate > now) return 'future';
    return e.monitored && m.monitored ? 'missing' : 'skipped';
  };
  // Search now only looks for what is missing, so it hides when nothing is.
  const searchable = m && (m.type === 'movie' ? m.monitored && m.status !== 'available' && !active.length && !releases?.searchFrom
    : episodes.some((e) => e.season > 0 && epState(e) === 'missing'));

  const canManageFiles = manage && (files.length > 0 || m?.hasFile || episodes.some((e) => e.hasFile));

  useCommands(m ? [
    m.links?.jellyfin && { label: 'Open in Jellyfin', icon: 'play', words: 'watch play', run: newTab(m.links.jellyfin) },
    manage && searchable && { label: `Search now for ${m.title}`, icon: 'search', words: 'find missing', run: search },
    manage && m.type === 'movie' && { label: 'Choose a release by hand', icon: 'list', words: 'manual search', run: () => pick(0, 0) },
    manage && { label: m.monitored ? 'Stop monitoring' : 'Monitor', icon: 'eye', words: 'unmonitor', run: monitor },
    { label: 'Cast, trailer and similar titles', words: 'more details tmdb similar recommended', icon: 'info', run: () => { location.hash = `#/tmdb/${m.type}/${m.tmdbId}`; } },
    canManageFiles && { label: 'Manage files', icon: 'trash', words: 'delete movie series season episode disk space', run: () => setManaging(true) },
    manage && { label: `Remove ${m.title} from seer`, icon: 'trash', words: 'delete', run: remove },
  ] : []);

  if (error && !data) return <Error error={error} />;
  if (!data) return <Skeleton kind="title" />;
  const states = episodes.map(epState);
  // An unmonitored series keeps what its seasons were set to, but does nothing with it.
  const paused = !m.monitored && episodes.some((e) => e.monitored && e.season > 0);
  // Until you choose, the season with something going on is open.
  const lively = [...seasons].reverse().find((sn) => episodes.some((e) => e.season === sn && ['downloading', 'missing'].includes(epState(e))));
  const quality = manage && <label class="title-quality"><span>Quality</span><QualitySelect value={m.resolutions} onChange={setQuality} /></label>;
  // What you do to the title in seer. On a wide screen it stays in view, in the side column.
  const controls = manage && (
    <>
      <button class={!m.monitored && m.status !== 'available' ? 'solid' : ''} onClick={monitor}>{m.monitored ? 'Unmonitor' : 'Monitor'}</button>
      {canManageFiles && <button onClick={() => setManaging(true)}><Icon name="trash" size={16} />Manage files</button>}
      <button class="danger" onClick={remove}>Remove</button>
    </>
  );
  const openByDefault = lively ?? (seasons.length === 1 ? seasons[0] : null);

  return (
    <TitlePage poster={m.posterPath} backdrop={m.backdropPath} title={m.title} year={m.year}
      side={wide && (
        <>
          <dl class="info-list">
            {m.type === 'tv' && m.episodeCount > 0 && <div><dt>Episodes</dt><dd>{m.episodeFiles} of {m.episodeCount}</dd></div>}
            {files.length > 0 && <div><dt>On disk</dt><dd>{bytes(files.reduce((n, f) => n + f.size, 0))} in {plural(files.length, 'file')}</dd></div>}
            {files.some((f) => f.resolution) && <div><dt>Quality on disk</dt><dd>{[...new Set(files.map((f) => f.resolution).filter(Boolean))].join(', ')}</dd></div>}
            <div><dt>Added</dt><dd>{day(m.addedAt)}</dd></div>
            {m.lastSearchAt && <div><dt>Last search</dt><dd>{ago(m.lastSearchAt)}</dd></div>}
          </dl>
          {releases && <><h3>Release dates</h3><ReleaseDates {...releases} /></>}
          {quality}
          {manage && <div class="actions">{controls}</div>}
        </>
      )}
      head={<>
        <p class="inline"><Badge status={m.status} />{!m.monitored && <span class="muted">Not monitored</span>}</p>
        <p class="lead">{summary(m, states, active, releases)}</p>
        {!wide && releases && <ReleaseDates {...releases} />}
        <p class="overview">{m.overview}</p>
        <div class="actions">
          <ExtLinks links={m.links} />
          {manage && (
            <>
              {searchable && <button class="solid" onClick={search}><Icon name="search" size={16} />Search now</button>}
              {m.type === 'movie' && <button onClick={() => pick(0, 0)}>Choose release</button>}
            </>
          )}
          {/* Who manages the library has Unmonitor for this. */}
          {!manage && <WithdrawButtons requests={own} onDone={() => { reload(); reloadWaiting(); reloadOwn(); }} />}
          {m.type === 'movie' && !manage && can('request') && !m.monitored && m.status !== 'available' && (isWaiting()
            ? <span class="tag">Waiting for approval</span>
            : <button class="solid" disabled={asking} onClick={() => get([], m.title)}><Icon name="plus" size={16} />{getLabel} this movie</button>)}
          <a class="button" href={`#/tmdb/${m.type}/${m.tmdbId}`}><Icon name="info" size={16} />Cast, trailer and similar titles</a>
          {!wide && controls}
        </div>
        {!wide && quality}
      </>}>

      {manual && !manual.season && !manual.episode && m.type === 'movie' && (
        <Releases mediaId={id} {...manual} onClose={() => setManual(null)} onGrab={() => { setManual(null); reload(); }} />
      )}

      {can('manage_downloads') && active.length > 0 && (
        <><h2>Downloading</h2><DownloadList items={active} reload={reload} compact /></>
      )}

      {m.type === 'tv' && (
        <>
          <h2>Seasons</h2>
          <p class="legend small">{['have', 'downloading', 'missing', 'future', 'skipped'].map((s) => <span key={s}><i class={`cell ${s}`} />{epLabels[s]}</span>)}</p>
        </>
      )}
      {m.type === 'tv' && seasons.map((sn) => {
        const eps = episodes.filter((e) => e.season === sn);
        const have = eps.filter((e) => e.hasFile).length;
        const unaired = eps.filter((e) => !e.airDate || e.airDate > now).length;
        const isOpen = open[sn] ?? sn === openByDefault;
        const name = sn === 0 ? 'Specials' : `Season ${sn}`;
        const monitored = eps.some((e) => e.monitored);
        const gettable = sn > 0 && eps.some((e) => !e.hasFile && !e.monitored);
        return (
          <div class={`season ${isOpen ? 'open' : ''}`} key={sn}>
            <div class="season-head">
              <button class="season-toggle" aria-expanded={isOpen} onClick={() => setOpen({ ...open, [sn]: !isOpen })}>
                <Icon name={isOpen ? 'open' : 'right'} />
                <span class="season-title"><strong>{name}</strong>
                  <span class="muted small">{have} of {plural(eps.length, 'episode')}{unaired ? `, ${unaired} not out yet` : ''}{!monitored ? ', not monitored' : m.monitored ? ', monitored' : ', paused, series not monitored'}</span></span>
                <span class="strip" aria-hidden="true">{eps.map((e) => <i key={e.id} class={`cell ${epState(e)}`} />)}</span>
              </button>
              {!manage && can('request') && gettable && (isWaiting(sn)
                ? <span class="tag">Waiting for approval</span>
                : <button class="solid" disabled={asking} onClick={() => get([sn], name)}><Icon name="plus" size={16} />{getLabel} {name.toLowerCase()}</button>)}
              {/* While the series is off, switching one season on would also wake the others. */}
              {manage && !paused && (!monitored || gettable) && <button class={`monitor ${gettable ? 'solid' : ''}`} onClick={() => monitorSeason(sn, name, true)}>{monitored ? 'Monitor all' : 'Monitor'}</button>}
              {manage && !paused && monitored && <button class="monitor" onClick={() => monitorSeason(sn, name, false)}>Unmonitor</button>}
              {manage && <button title={`See every release of ${name} and choose one yourself`} onClick={() => pick(sn, 0)}>Choose release</button>}
            </div>
            {manual && manual.season === sn && (
              <Releases key={manual.episode} mediaId={id} {...manual} onClose={() => setManual(null)} onGrab={() => { setManual(null); reload(); }} />
            )}
            {isOpen && (
              <div class="episodes">
                {eps.map((e) => {
                  const st = epState(e);
                  return (
                    <div class={`ep ${st}`} key={e.id}>
                      <b class="ep-num">{e.episode}</b>
                      <span class="ep-main"><strong>{e.title || `Episode ${e.episode}`}</strong><span class="muted small">{e.airDate ? day(e.airDate) : 'No air date'}</span></span>
                      <span class={`tag ${st}`}>{epLabels[st]}</span>
                      {manage && <button class="icon" aria-label={`Choose a release for episode ${e.episode}`} title="Choose a release for this episode" onClick={() => pick(sn, e.episode)}><Icon name="search" size={16} /></button>}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        );
      })}

      {(files.length > 0 || canManageFiles) && (
        <div class="files-section">
          {canManageFiles && <button onClick={() => setManaging(true)}><Icon name="trash" size={16} />Manage files</button>}
          <Drawer title={`Files (${files.length})`} open={showFiles} onToggle={() => setShowFiles(!showFiles)}>
            <div class="files">{files.map((f) => <FileRow key={f.id} f={f} wanted={subtitleLanguages} canFind={canFindSubtitles} reload={reload} />)}</div>
          </Drawer>
        </div>
      )}
      {choosing && <MonitorSeries media={m} episodes={episodes} onChoose={monitorSeries} onClose={() => setChoosing(false)} />}
      {managing && <ManageFiles media={m} episodes={episodes} downloads={active.length} onClose={() => setManaging(false)} reload={reload} />}
      {can('manage_downloads') && past.length > 0 && (
        <Drawer title={`Earlier downloads (${past.length})`} open={showPast} onToggle={() => setShowPast(!showPast)}>
          <DownloadList items={past} reload={reload} compact />
        </Drawer>
      )}
      <h2>History</h2>
      <History mediaId={id} />
    </TitlePage>
  );
}

const subLabels = { embedded: 'in the file', sidecar: '.srt', downloaded: 'downloaded', cleaned: 'cleaned', missing: 'missing' };

// FileRow shows a file and where its subtitles come from. A missing language
// opens the picker, one that is there opens its text.
function FileRow({ f, wanted, canFind, reload }) {
  const [lang, setLang] = useState(null);
  const [viewing, setViewing] = useState(null);
  const langs = Object.entries(f.subtitles || {}).filter(([l, st]) => st !== 'missing' || wanted.includes(l));
  return (
    <div class="file">
      <code>{f.path}</code>
      <div class="inline">
        <span class="muted small">{bytes(f.size)}</span>
        {langs.map(([l, st]) => (st === 'missing' && can('manage_library')
          ? <button key={l} class="tag missing" title={`Choose ${languageName(l)} subtitles`} onClick={() => setLang(l)}>{l.toUpperCase()} missing<Icon name="right" size={14} /></button>
          : st !== 'missing' && can('manage_library')
            ? <button key={l} class="tag have" title={`Open ${languageName(l)} subtitles`} onClick={() => setViewing(l)}>{l.toUpperCase()} {f.subtitlesHI?.[l] && 'HI '}{subLabels[st] || st}<Icon name="right" size={14} /></button>
            : <span key={l} class={`tag ${st === 'missing' ? 'missing' : 'have'}`}>{l.toUpperCase()} {f.subtitlesHI?.[l] && 'HI '}{subLabels[st] || st}</span>))}
        {wanted.length > 0 && can('manage_library') && (
          <button class="tag" onClick={() => setLang(wanted.find((l) => !f.subtitles?.[l] || f.subtitles[l] === 'missing') || wanted[0])}><Icon name="search" size={14} />Find subtitles</button>
        )}
        {!langs.length && wanted.length > 0 && <span class="muted small">Subtitles not checked yet</span>}
      </div>
      {lang && <SubtitlePicker f={f} first={lang} wanted={wanted} canFind={canFind} onClose={() => setLang(null)} onDone={(open) => { setLang(null); if (open) setViewing(open); reload(); }} />}
      {viewing && <SubtitleView f={f} lang={viewing} onClose={() => setViewing(null)} />}
    </div>
  );
}

// The languages to choose from, next to the ones in Settings.
const allLanguages = ['ar', 'bg', 'bn', 'bs', 'ca', 'cs', 'da', 'de', 'el', 'en', 'es', 'et', 'eu', 'fa', 'fi', 'fr', 'gl', 'he', 'hi', 'hr',
  'hu', 'id', 'is', 'it', 'ja', 'ka', 'ko', 'lt', 'lv', 'mk', 'ms', 'nl', 'no', 'pl', 'pt-br', 'pt-pt', 'ro', 'ru', 'sk', 'sl', 'sq', 'sr',
  'sv', 'ta', 'te', 'th', 'tl', 'tr', 'uk', 'ur', 'vi', 'zh-cn', 'zh-tw'];

function LanguageSelect({ value, wanted, onChange }) {
  const option = (l) => <option key={l} value={l}>{languageName(l)}</option>;
  const others = allLanguages.filter((l) => !wanted.includes(l)).sort((a, b) => languageName(a).localeCompare(languageName(b)));
  return (
    <label class="picker-language">Language
      <select value={value} onChange={(e) => onChange(e.currentTarget.value)}>
        <optgroup label="Your languages">{wanted.map(option)}</optgroup>
        <optgroup label="Other languages">{others.map(option)}</optgroup>
      </select>
    </label>
  );
}

// SubtitlePicker lists what the subtitle sites have for a file, best match first.
function SubtitlePicker({ f, first, wanted, canFind, onClose, onDone }) {
  const [lang, setLang] = useState(first);
  const there = ['sidecar', 'downloaded', 'cleaned'].includes(f.subtitles?.[lang]);
  const name = languageName(lang);
  const { data, error, loading } = useFetch(canFind ? `/files/${f.id}/subtitles/${lang}` : null, 0, { fresh: true });
  const [busy, setBusy] = useState(null);
  const [err, setErr] = useState(null);
  const choose = async (s) => {
    setBusy(s); setErr(null);
    try { await api.post(`/files/${f.id}/subtitles/${lang}`, s); toast(`${name} subtitles added.`); } catch (e) { setErr(e); setBusy(null); return; }
    // With hearing-impaired tags, show them right away.
    const v = await api.get(`/files/${f.id}/subtitles/${lang}/content`).catch(() => null);
    onDone(v && (v.hi || v.cleaned) ? lang : null);
  };
  return (
    <Modal label={`${name} subtitles`} class="picker" onClose={onClose}>
      <div class="picker-head">
        <div><h2>{name} subtitles</h2><span class="muted small wrap">{f.path.split('/').pop()}</span></div>
        <button class="icon plain" aria-label="Close" onClick={onClose}><Icon name="x" /></button>
      </div>
      {canFind && <div class="picker-bar"><LanguageSelect value={lang} wanted={wanted} onChange={(l) => { setErr(null); setLang(l); }} /></div>}
      <Error error={error || err} />
      <div class="picker-list">
        {canFind && there && <p>This file already has {name} subtitles next to it. seer doesn't replace those.</p>}
        {!canFind && (
          <p>No subtitle site is turned on. {can('manage_settings')
            ? <a href="#/settings/subtitles" onClick={onClose}>Turn one on in Settings</a> : 'Ask your administrator to turn one on.'}</p>
        )}
        {canFind && loading && <Spinner />}
        {data && !data.length && <p class="muted">No {name} subtitles found for this file.</p>}
        {data?.map((s) => (
          <div class="release" key={`${s.provider} ${s.id}`}>
            <div>
              <strong class="wrap">{s.release || 'Unknown release'}</strong>
              <div class="stats muted small">
                <span>{s.provider}</span>
                <span>{Math.floor(s.score)}% match</span>
                {s.rating > 0 && <span>{`★ ${s.rating.toFixed(1)}${s.votes ? ` (${plural(s.votes, 'vote')})` : ''}`}</span>}
                {s.downloads > 0 && <span>{plural(s.downloads, 'download')}</span>}
                {s.hashMatch && <span class="good">Made for this file</span>}
                {s.trusted && <span>Trusted uploader</span>}
                {s.hearingImpaired && <span class="tag" title="For the hearing-impaired. You can take the tags out after downloading.">HI</span>}
                {s.uncertain && <span class="bad">Maybe another episode</span>}
                {s.machineMade && <span class="bad">Machine translated</span>}
              </div>
            </div>
            <button disabled={busy != null || there} onClick={() => choose(s)}>{busy === s ? 'Adding…' : 'Choose'}</button>
          </div>
        ))}
      </div>
    </Modal>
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
  const [filter, setFilter] = useState('');
  const params = new URLSearchParams();
  if (season || episode) { params.set('season', season); params.set('episode', episode); }
  if (q) params.set('q', q);
  const qs = params.toString() ? `?${params}` : '';
  const { data, error, loading } = useFetch(`/media/${mediaId}/releases${qs}`, 0, { fresh: true });
  const [showRejected, setShowRejected] = useState(false);
  const [err, setErr] = useState(null);
  const grab = async (r) => {
    if (r.rejected.length && !await ask({ title: 'Download this rejected release?', text: `${r.title} was rejected: ${r.rejected.join(', ')}.`, options: [{ label: 'Download anyway', value: true, kind: 'primary' }] })) return;
    setErr(null);
    try {
      await api.post(`/media/${mediaId}/grab`, { release: r, season, episode });
      toast('Sent to qBittorrent.');
      onGrab();
    } catch (e) { setErr(e); }
  };
  const all = data?.releases || [];
  const shown = all.filter((r) => showRejected || !r.rejected.length);
  // Instant filter on the current results: every word must appear in the
  // title, indexer or quality.
  const words = filter.toLowerCase().split(/\s+/).filter(Boolean);
  const list = shown.filter((r) => {
    const hay = [r.title, r.indexer, r.info.resolution, r.info.source, r.info.codec].join(' ').toLowerCase();
    return words.every((w) => hay.includes(w));
  }).sort(sorters[sort]);
  const rejected = all.filter((r) => r.rejected.length).length;
  const label = episode ? ` for ${epCode(season, episode)}` : season ? ` for season ${season}` : '';
  return (
    <div class="panel">
      <div class="panel-head">
        <h3>Releases{label}</h3>
        <button onClick={onClose}><Icon name="x" size={16} />Close</button>
      </div>
      <form class="release-tools" onSubmit={(e) => { e.preventDefault(); setQ(text.trim()); }}>
        <input type="search" aria-label="Custom search text" placeholder="Custom search text (optional)" value={text} onInput={(e) => setText(e.currentTarget.value)} />
        <button type="submit">Search</button>
        <select aria-label="Sort" value={sort} onChange={(e) => setSort(e.currentTarget.value)}>
          <option value="score">Best first</option>
          <option value="seeders">Most seeders</option>
          <option value="size">Largest</option>
        </select>
        {data && <Check label={`Show rejected (${rejected})`} checked={showRejected} onChange={setShowRejected} />}
      </form>
      {all.length > 0 && (
        <div class="release-tools">
          <input type="search" aria-label="Filter results" placeholder="Filter these results, e.g. 720p complete" value={filter} onInput={(e) => setFilter(e.currentTarget.value)} />
          {words.length > 0 && <span class="muted small release-count">{list.length} of {shown.length}</span>}
        </div>
      )}
      {loading && <Spinner />}
      <Error error={error || err} />
      {data?.errors?.map((e) => <div class="warn small" key={e}><Icon name="warn" size={16} />{e}</div>)}
      <div class="releases">
        {list.map((r) => (
          <div class={`release ${r.rejected.length ? 'rejected' : ''}`} key={r.infoHash + r.indexer}>
            <div>
              <strong class="wrap">{r.title}</strong>
              <div class="stats muted small">
                <span>{[r.info.resolution || 'Unknown resolution', r.info.source, r.info.codec].filter(Boolean).join(' ')}</span>
                <span>{bytes(r.size)}</span><span>{plural(r.seeders, 'seed')}</span><span>{r.indexer}</span><span>score {r.score}</span>
              </div>
              {r.rejected.length > 0 && <div class="small bad">{r.rejected.join(' · ')}</div>}
            </div>
            <button onClick={() => grab(r)}>Grab</button>
          </div>
        ))}
        {data && !list.length && words.length > 0 && shown.length > 0 && <p class="muted">No results match “{filter.trim()}”.</p>}
        {data && !list.length && !(words.length > 0 && shown.length > 0) && <p class="muted">No acceptable releases.{rejected > 0 && !showRejected ? ` ${rejected} were rejected; tick “Show rejected” to see why.` : ''}</p>}
      </div>
    </div>
  );
}
