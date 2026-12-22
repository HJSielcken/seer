// The page of a title: what seer does with it and has of it, then everything
// TMDB knows about it.
import { useEffect, useState } from 'preact/hooks';
import { api, img, bytes, can } from './api.js';
import { clearCache, isTitle, useFetch, useWide } from './hooks.js';
import { Badge, Drawer, Error, ExtLinks, HitCard, isLeftAlone, Poster, QualitySelect, Skeleton, Spinner, Switch } from './components.jsx';
import { pages, useCommands } from './commands.js';
import { ask, Modal, toast } from './dialog.jsx';
import { DownloadList } from './activity.jsx';
import { History } from './more.jsx';
import { Icon } from './icons.jsx';
import { ManageFiles } from './files.jsx';
import { Menu } from './menu.jsx';
import { Subtitles } from './subtitle.jsx';
import { MonitorSeries, regularSeasons, RequestSeries, SeasonList, searchesFor } from './monitor.jsx';
import { canReport, Report, TitleProblems } from './problems.jsx';
import { Collection } from './collection.jsx';
import { requestPart, useMyRequests, withdraw } from './withdraw.jsx';
import { ago, day, epCode, finish, finishAt, isLive, languageName, plural, today } from './format.js';

// Action is a button on a title, or a link that looks like one.
function Action({ a, primary, busy }) {
  const cls = primary ? 'primary' : '';
  const inside = <><Icon name={a.icon} size={16} />{a.label}</>;
  return a.href
    ? <a class={`button ${cls}`} href={a.href} {...(a.href.startsWith('#') ? {} : { target: '_blank', rel: 'noreferrer' })}>{inside}</a>
    : <button class={cls} disabled={busy} title={a.hint} onClick={a.run}>{inside}</button>;
}

const newTab = (href) => () => window.open(href, '_blank', 'noreferrer');

// Back goes to the page you came from. Opened from an email there is none, and
// it leads to the library or to search.
function Back({ from, known }) {
  const path = (from || (known ? '/library' : '/search')).split('?')[0];
  const label = isTitle(path) ? 'Back' : pages.find((p) => p.path !== '/' && path.startsWith(p.path))?.label || (path === '/' ? pages[0].label : 'Back');
  return (
    <a class="back" href={`#${from || path}`} onClick={(e) => { if (from && !e.ctrlKey && !e.metaKey && !e.shiftKey) { e.preventDefault(); history.back(); } }}>
      <Icon name="left" size={16} />{label}
    </a>
  );
}

// TitlePage is a movie or series: picture, poster and heading, then the rest.
// With side, the facts stand in a column on the right that stays in view.
function TitlePage({ back, poster, backdrop, title, year, head, side, children }) {
  return (
    <section class="full title-page">
      {back}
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

// Facts is what TMDB says about a title. dates are the release dates seer goes
// by, when it knows the title.
function Facts({ item, type, dates }) {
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
      {item.genres?.length > 0 && <p class="genres">{item.genres.map((g) => g.name).join(', ')}</p>}
      {type === 'movie' && <ReleaseDates {...(dates || { cinema: item.release_date, digital: item.digitalRelease, physical: item.physicalRelease })} />}
      {next && <p>Next episode: {epCode(next.season_number, next.episode_number)} on {day(next.air_date)}.</p>}
    </>
  );
}

const epLabels = { have: 'Ready', downloading: 'Downloading', future: 'Not out yet', tba: 'No date yet', searching: 'Searching', skipped: 'Not downloaded' };

// summary says in a sentence or two what you have and what happens next.
function summary(m, states, active, releases) {
  const next = active.map(finish).filter(Boolean).sort((a, b) => a - b)[0];
  const when = next ? ` It should be ready ${finishAt(next)}.` : '';
  if (m.status === 'pending') return 'Someone has to approve this first. seer starts looking after that.';
  if (m.status === 'declined') return 'The request for this was declined, so seer is not looking for it.';
  if (m.type === 'movie') {
    if (active.length) return `Downloading now.${when}`;
    if (m.status === 'available') return 'You can watch it.';
    if (m.monitored && releases?.searchFrom) {
      return `Not available at home yet. seer starts looking on ${day(releases.searchFrom)}${releases.estimated ? ', or earlier if a digital or disc date is announced' : ''}.`;
    }
    return m.monitored ? 'Not here yet. seer keeps looking for it.' : 'Auto-download is off, so seer is not looking for it.';
  }
  const n = (s) => states.filter((x) => x === s).length;
  return [
    m.episodeFiles || (m.monitored && m.episodeCount) ? `You have ${m.episodeFiles} of ${plural(m.episodeCount, 'episode')}.` : 'No episodes yet.',
    n('downloading') ? `${n('downloading')} downloading${next ? `, the first ready ${finishAt(next)}` : ''}.` : null,
    n('searching') ? `seer is looking for ${n('searching')} more.` : null,
    n('future') ? `${n('future')} not out yet.` : null,
    m.monitored && m.newEpisodes === 'episodes' && !n('searching') ? 'seer gets new episodes when they air.' : null,
    m.monitored ? null : 'Auto-download is off, so seer is not looking for anything.',
  ].filter(Boolean).join(' ');
}

// useTitle loads both halves of a title: media is what seer has of it (null
// when it isn't in the library), tmdb everything else. One doesn't wait for
// the other, and the library half works without TMDB.
function useTitle({ mediaId, type, tmdbId }) {
  const [known, setKnown] = useState(mediaId || null);
  const media = useFetch(known ? `/media/${known}` : null, 5000);
  const m = media.data?.media;
  const kind = type || m?.type;
  const number = tmdbId || m?.tmdbId;
  const tmdb = useFetch(kind ? `/tmdb/${kind}/${number}` : null, 30000);
  // Without TMDB's answer the library itself tells whether the title is in it.
  const lost = !!tmdb.error && !tmdb.data && !known;
  const library = useFetch(lost ? '/library' : null);
  const found = tmdb.data ? tmdb.data.library?.media.id : library.data?.find((x) => x.type === kind && x.tmdbId === number)?.id;
  useEffect(() => { if (found) setKnown(found); }, [found]);
  return {
    data: media.data, m, item: tmdb.data?.movie || tmdb.data?.show, type: kind, tmdbId: number, tmdbError: tmdb.error,
    error: known ? media.error : lost && !library.loading ? tmdb.error : null,
    loading: known || found ? !media.data : !tmdb.data,
    reload: () => Promise.all([media.reload(), tmdb.reload()]),
  };
}

export function Title({ from, ...at }) {
  const { data, m, item, type, tmdbId, tmdbError, error, loading, reload } = useTitle(at);
  const id = m?.id;
  const [manual, setManual] = useState(null); // {season, episode}
  const [showFiles, setShowFiles] = useState(false);
  const [managing, setManaging] = useState(false);
  const [choosing, setChoosing] = useState(false); // what to monitor of a series
  const [requesting, setRequesting] = useState(false); // what to request of a series
  const [settingQuality, setSettingQuality] = useState(false);
  const [reporting, setReporting] = useState(false);
  const [showPast, setShowPast] = useState(false);
  const [showHistory, setShowHistory] = useState(false);
  const [trailer, setTrailer] = useState(false);
  const [open, setOpen] = useState({});
  const [busy, setBusy] = useState(false);
  const wide = useWide();
  const manage = can('manage_library');

  const { data: waiting, reload: reloadWaiting } = useFetch(can('request') ? '/requests?status=pending' : null, 15000);
  const [own, reloadOwn] = useMyRequests(type, tmdbId);
  const reloadAll = () => Promise.all([reload(), reloadWaiting(), reloadOwn()]);

  const title = m?.title || item?.title || item?.name;
  const rich = item?.rich || {};
  const links = m?.links || (item && {
    tmdb: `https://www.themoviedb.org/${type}/${tmdbId}`,
    imdb: item.imdb_id || item.external_ids?.imdb_id ? `https://www.imdb.com/title/${item.imdb_id || item.external_ids.imdb_id}/` : null,
  });

  // run does something to the title and tells how it went. fn gives the sentence.
  const run = async (fn) => {
    setBusy(true);
    try { const text = await fn(); await reloadAll(); if (text) toast(text); } catch (e) { toast(e.message, true); }
    setBusy(false);
  };
  const search = () => run(async () => { await api.post(`/media/${id}/search`); setTimeout(reload, 5000); return 'Searching in the background.'; });
  const monitor = () => {
    if (type === 'tv' && !m.monitored) { setChoosing(true); return; }
    run(async () => {
      await api.patch(`/media/${id}`, { monitored: !m.monitored });
      return m.monitored ? `Auto-download is off for ${title}.`
        : m.status === 'available' ? `Auto-download is on for ${title}.`
        : releases?.searchFrom ? `seer starts looking for ${title} on ${day(releases.searchFrom)}.` : `seer is looking for ${title}.`;
    });
  };
  const monitorSeries = (choice) => run(async () => {
    const n = searchesFor(data.episodes, choice);
    await api.patch(`/media/${id}`, { monitored: true, ...(Array.isArray(choice) ? { seasons: choice } : choice === 'before' ? {} : { monitor: choice }) });
    setChoosing(false);
    return n ? `seer is looking for ${plural(n, 'episode')} of ${title}.` : `Auto-download is on for ${title}.`;
  });
  const monitorSeason = (sn, name, monitored) => run(async () => {
    await api.patch(`/media/${id}/seasons/${sn}`, { monitored });
    return monitored ? `Auto-download is on for ${name.toLowerCase()}.` : `Auto-download is off for ${name.toLowerCase()}.`;
  });
  const monitorEpisode = (e, monitored) => run(async () => {
    await api.patch(`/media/${id}/episodes/${e.id}`, { monitored });
    return `Auto-download is ${monitored ? 'on' : 'off'} for episode ${e.episode}.`;
  });
  const setQuality = (resolutions) => run(async () => { await api.patch(`/media/${id}`, { resolutions }); return 'Quality saved.'; });
  const remove = async () => {
    if (!await ask({ title: `Remove ${title} from seer?`, text: 'Files on disk are not touched.', options: [{ label: 'Remove', value: true, kind: 'delete' }] })) return;
    try { await api.del(`/media/${id}`); clearCache(); location.hash = '#/library'; } catch (e) { toast(e.message, true); }
  };
  const addOnly = () => run(async () => { await api.post('/library', { type, tmdbId }); return `${title} is in the library. seer doesn't look for it yet.`; });
  // With auto-approve a request starts right away, otherwise it waits.
  const requestNow = (seasons, what) => run(async () => {
    const res = await api.post('/requests', { type, tmdbId, seasons });
    return can('auto_approve') || res?.monitored ? `${what} requested. seer is searching for it.` : `${what} requested. It waits for approval.`;
  });
  const request = () => (type === 'tv' ? setRequesting(true) : requestNow([], title));

  const { episodes = [], downloads = [], files = [], subtitleLanguages = [], canFindSubtitles, releases } = data || {};
  const pick = (season, episode) => setManual({ season, episode });
  const pending = (waiting || []).filter((r) => m && r.mediaId === id);
  const whole = (r) => !r.seasons?.length && ['', 'all'].includes(r.monitor);
  const isWaiting = (sn) => pending.some((r) => whole(r) || r.seasons?.includes(sn));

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
    return e.monitored && m.monitored ? 'searching' : 'skipped';
  };
  // Search now only looks for what is missing, so it hides when nothing is.
  const searchable = m && manage && (type === 'movie' ? m.monitored && m.status !== 'available' && !active.length && !releases?.searchFrom
    : episodes.some((e) => e.season > 0 && epState(e) === 'searching'));
  const canManageFiles = manage && (files.length > 0 || m?.hasFile || episodes.some((e) => e.hasFile));

  // Who manages the library monitors. Others request what isn't here, isn't
  // looked for, and wasn't asked for yet.
  const running = !!item?.next_episode_to_air || item?.status === 'Returning Series';
  const more = !m || (type === 'movie' ? !m.monitored && m.status !== 'available'
    : !m.monitored || episodes.some((e) => e.season > 0 && !e.hasFile && !e.monitored) || (running && m.newEpisodes !== 'episodes'));
  const canRequest = can('request') && !(m && manage) && more && !own.some(whole);
  const requestLabel = m?.monitored || own.length ? 'Request more' : 'Request';
  const review = can('manage_requests') && pending.length > 0;

  // Those with lead are buttons, the first of them the big one. What you need
  // less often is in the menu.
  const actions = m || item ? [
    links?.jellyfin && { label: 'Open in Jellyfin', icon: 'play', words: 'watch play', lead: true, href: links.jellyfin },
    review && { label: pending.length > 1 ? 'Review requests' : 'Review request', icon: 'requests', words: 'approve decline', lead: true, href: '#/requests?show=pending' },
    canRequest && { label: requestLabel, icon: 'plus', lead: true, run: request },
    m && manage && { label: `Turn ${m.monitored ? 'off' : 'on'} auto-download`, icon: 'activity', words: 'monitor unmonitor', lead: true, auto: true, run: monitor },
    rich.trailer && { label: 'Trailer', icon: 'play', lead: true, calm: true, trailer: true },
    m && manage && type === 'movie' && { label: 'Pick download', icon: 'list', words: 'choose release manual search by hand', lead: true, calm: true, run: () => pick(0, 0) },
    !m && manage && { label: 'Add to library', icon: 'library', hint: 'Without searching for it', words: 'track', lead: true, calm: true, run: addOnly },
    searchable && { label: 'Download now', icon: 'search', hint: 'Looks for it right away', words: 'search find missing', run: search },
    m && manage && { label: 'Quality', icon: 'settings', hint: m.resolutions?.length ? m.resolutions.join(', then ') : 'As in Settings', words: 'resolution', run: () => setSettingQuality(true) },
    m && canReport(m, episodes) && { label: 'Report a problem', icon: 'warn', words: 'audio subtitles video broken', run: () => setReporting(true) },
    ...(m && manage ? [] : own.map((r) => ({ label: `Withdraw request${own.length > 1 && requestPart(r) ? ` for ${requestPart(r)}` : ''}`, icon: 'x', danger: true, run: async () => { await withdraw(r); reloadAll(); } }))),
    m && manage && { label: 'Remove from seer', icon: 'trash', danger: true, words: 'delete', run: remove },
  ].filter(Boolean) : [];
  const buttons = actions.filter((a) => a.lead);
  const others = actions.filter((a) => !a.lead);

  useCommands([
    ...actions.filter((a) => !a.trailer).map((a) => ({ ...a, label: a.label === 'Open in Jellyfin' ? a.label : `${a.label}: ${title}`, run: a.run || (a.href.startsWith('#') ? () => { location.hash = a.href; } : newTab(a.href)) })),
    canManageFiles && { label: 'Manage files', icon: 'trash', words: 'delete movie series season episode disk space', run: () => setManaging(true) },
    rich.trailer && { label: trailer ? 'Close the trailer' : 'Play the trailer', icon: 'play', run: () => setTrailer(!trailer) },
  ]);

  const back = <Back from={from} known={!!at.mediaId} />;
  if (error && !data) return <section>{back}<Error error={error} /></section>;
  if (loading) return <Skeleton kind="title" />;

  const states = episodes.map(epState);
  // A series that is off keeps what its seasons were set to, but does nothing with it.
  const isOn = (e) => m.monitored && e.monitored;
  // Until you choose, the season with something going on is open.
  const lively = [...seasons].reverse().find((sn) => episodes.some((e) => e.season === sn && ['downloading', 'searching'].includes(epState(e))));
  const openByDefault = lively ?? (seasons.length === 1 ? seasons[0] : null);
  const about = (
    <>
      {item ? <Facts item={item} type={type} dates={releases} /> : releases && <ReleaseDates {...releases} />}
      <Providers p={rich.providers} />
      <ExtLinks links={links} />
    </>
  );
  const seasonActions = (sn, name, eps) => {
    const monitored = eps.some(isOn);
    const gettable = sn > 0 && eps.some((e) => !e.hasFile && !isOn(e));
    return [
      // seer doesn't look for specials.
      sn > 0 && (!monitored || gettable) && { label: monitored ? 'Auto-download all episodes' : 'Turn on auto-download', icon: 'activity', run: () => monitorSeason(sn, name, true) },
      { label: 'Pick download', icon: 'list', hint: 'See what there is and pick one yourself', run: () => pick(sn, 0) },
      monitored && { label: 'Turn off auto-download', icon: 'x', run: () => monitorSeason(sn, name, false) },
    ];
  };

  // Of a season that is partly on it says for how many episodes.
  const seasonState = (eps) => {
    const on = eps.filter(isOn).length;
    const part = on > 0 && eps.some((e) => !e.hasFile && !isOn(e));
    return `, auto-download ${part ? `on for ${on}` : on ? 'on' : 'off'}`;
  };
  const episodeActions = (e) => [
    e.season > 0 && !e.hasFile && !isOn(e) && { label: 'Turn on auto-download', icon: 'activity', hint: 'Only this episode', run: () => monitorEpisode(e, true) },
    { label: 'Pick download', icon: 'list', hint: 'See what there is and pick one yourself', run: () => pick(e.season, e.episode) },
    isOn(e) && { label: 'Turn off auto-download', icon: 'x', run: () => monitorEpisode(e, false) },
  ];

  return (
    <TitlePage back={back} poster={m?.posterPath || item?.poster_path} backdrop={m?.backdropPath || item?.backdrop_path} title={title}
      year={m?.year || (item?.release_date || item?.first_air_date || '').slice(0, 4)}
      side={wide && (
        <>
          {m && (
            <dl class="info-list">
              {type === 'tv' && m.episodeCount > 0 && <div><dt>Episodes</dt><dd>{m.episodeFiles} of {m.episodeCount}</dd></div>}
              {files.length > 0 && <div><dt>On disk</dt><dd>{bytes(files.reduce((n, f) => n + f.size, 0))} in {plural(files.length, 'file')}</dd></div>}
              {files.some((f) => f.resolution) && <div><dt>Quality on disk</dt><dd>{[...new Set(files.map((f) => f.resolution).filter(Boolean))].join(', ')}</dd></div>}
              <div><dt>Added</dt><dd>{day(m.addedAt)}</dd></div>
              {m.lastSearchAt && <div><dt>Last search</dt><dd>{ago(m.lastSearchAt)}</dd></div>}
            </dl>
          )}
          {about}
        </>
      )}
      head={<>
        {m && <p class="inline"><Badge status={m.status} />{isLeftAlone(m) && <span class="muted">Auto-download off</span>}</p>}
        {m ? <p class="lead">{summary(m, states, active, releases)}</p> : item.tagline && <p class="tagline">{item.tagline}</p>}
        <p class="overview">{item?.overview || m?.overview}</p>
        <div class="actions">
          {buttons.map((a, i) => (a.trailer
            ? <button key={a.label} aria-expanded={trailer} onClick={() => setTrailer(!trailer)}><Icon name={trailer ? 'x' : 'play'} size={16} />Trailer</button>
            : a.auto
              ? <button key="auto" class="auto" role="switch" aria-checked={m.monitored} disabled={busy} onClick={a.run}>Auto-download<i aria-hidden="true" /></button>
              : <Action key={a.label} a={a} primary={!i && !a.calm} busy={busy} />))}
          <Menu label={`More for ${title}`} items={others} />
        </div>
        {!m && !wide && <div>{about}</div>}
      </>}>

      {trailer && rich.trailer && (
        <div class="trailer"><iframe title={`Trailer of ${title}`} src={`https://www.youtube-nocookie.com/embed/${rich.trailer}?autoplay=1`} allow="autoplay; encrypted-media" allowFullScreen /></div>
      )}
      {manual && (
        <Releases mediaId={id} title={title} {...manual} onClose={() => setManual(null)} onGrab={() => { setManual(null); reload(); }} />
      )}
      {settingQuality && (
        <Modal title={`Quality of ${title}`} class="ask" onClose={() => setSettingQuality(false)}>
          <p>Which resolution should seer get, and what if that does not exist?</p>
          <QualitySelect value={m.resolutions} disabled={busy} onChange={async (v) => { await setQuality(v); setSettingQuality(false); }} />
          <div class="actions"><button class="plain" onClick={() => setSettingQuality(false)}>Cancel</button></div>
        </Modal>
      )}
      {choosing && <MonitorSeries media={m} episodes={episodes} onChoose={monitorSeries} onClose={() => setChoosing(false)} />}
      {requesting && <RequestSeries tmdbId={tmdbId} title={title} onClose={() => setRequesting(false)} onDone={async (msg) => { await reloadAll(); setRequesting(false); toast(msg); }} />}
      {managing && <ManageFiles media={m} episodes={episodes} downloads={active.length} onClose={() => setManaging(false)} reload={reload} />}

      {reporting && <Report media={m} episodes={episodes} onClose={() => setReporting(false)} />}

      {id && <TitleProblems mediaId={id} />}
      {can('manage_downloads') && active.length > 0 && (
        <><h2>Downloading</h2><DownloadList items={active} reload={reload} compact /></>
      )}

      {!m && regularSeasons(item).length > 0 && <><h2>Seasons</h2><SeasonList seasons={regularSeasons(item)} /></>}
      {seasons.length > 0 && (
        <>
          <h2>Seasons</h2>
          <p class="legend small">{['have', 'downloading', 'searching', 'future', 'skipped'].map((s) => <span key={s}><i class={`cell ${s}`} />{epLabels[s]}</span>)}</p>
        </>
      )}
      {seasons.map((sn) => {
        const eps = episodes.filter((e) => e.season === sn);
        const have = eps.filter((e) => e.hasFile).length;
        const unaired = eps.filter((e) => !e.airDate || e.airDate > now).length;
        const isOpen = open[sn] ?? sn === openByDefault;
        const name = sn === 0 ? 'Specials' : `Season ${sn}`;
        // One that waits as a whole says so at the top.
        const waits = isWaiting(sn);
        return (
          <div class={`season ${isOpen ? 'open' : ''}`} key={sn}>
            <div class="season-head">
              <button class="season-toggle" aria-expanded={isOpen} onClick={() => setOpen({ ...open, [sn]: !isOpen })}>
                <Icon name={isOpen ? 'open' : 'right'} />
                <span class="season-title"><strong>{name}</strong>
                  <span class="muted small">{have} of {plural(eps.length, 'episode')}{unaired ? `, ${unaired} not out yet` : ''}{seasonState(eps)}</span></span>
                <span class="strip" aria-hidden="true">{eps.map((e) => <i key={e.id} class={`cell ${epState(e)}`} />)}</span>
              </button>
              {waits && !pending.some(whole) && <span class="tag">Waiting for approval</span>}
              {!waits && !manage && can('request') && sn > 0 && eps.some((e) => !e.hasFile && !isOn(e))
                && <button disabled={busy} aria-label={`Request ${name.toLowerCase()}`} onClick={() => requestNow([sn], name)}><Icon name="plus" size={16} />Request</button>}
              {manage && <Menu small label={`More for ${name.toLowerCase()}`} items={seasonActions(sn, name, eps)} />}
            </div>
            {isOpen && (
              <div class="episodes">
                {eps.map((e) => {
                  const st = epState(e);
                  return (
                    <div class={`ep ${st}`} key={e.id}>
                      <b class="ep-num">{e.episode}</b>
                      <span class="ep-main"><strong>{e.title || `Episode ${e.episode}`}</strong><span class="muted small">{e.airDate ? day(e.airDate) : 'No air date'}</span></span>
                      <span class={`tag ${st}`}>{epLabels[st]}</span>
                      {manage && <Menu small label={`More for ${epCode(e.season, e.episode)}`} items={episodeActions(e)} />}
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
      {can('manage_downloads') && past.length > 0 && (
        <Drawer title={`Earlier downloads (${past.length})`} open={showPast} onToggle={() => setShowPast(!showPast)}>
          <DownloadList items={past} reload={reload} compact />
        </Drawer>
      )}
      {m && <Drawer title="History" open={showHistory} onToggle={() => setShowHistory(!showHistory)}><History mediaId={id} /></Drawer>}

      {m && !wide && <div class="about"><h2>About</h2>{about}</div>}
      {!item && tmdbError && <p class="muted">Cast and similar titles are not available: {tmdbError.message}</p>}
      {type === 'movie' && <Collection movieId={tmdbId} />}
      <People cast={rich.cast} />
      {[['Recommended', rich.recommendations], ['Similar', rich.similar]].map(([h, list]) => list?.length > 0 && (
        <div key={h}><h2>{h}</h2><div class="scroller">{list.map((x) => <HitCard key={x.tmdbId} r={{ ...x, type: x.type || type }} />)}</div></div>
      ))}
    </TitlePage>
  );
}

// FileRow shows a file and which of your languages it has subtitles in. All
// its subtitles are in the dialog behind it.
function FileRow({ f, wanted, canFind, reload }) {
  const [open, setOpen] = useState(null); // {find: language to search in}
  const manage = can('manage_library');
  const checked = wanted.some((l) => f.subtitles?.[l]);
  return (
    <div class="file">
      <code>{f.path}</code>
      <div class="inline">
        <span class="muted small">{bytes(f.size)}</span>
        {checked && wanted.map((l) => {
          const there = f.subtitles[l] && f.subtitles[l] !== 'missing';
          const text = `${l.toUpperCase()}${there ? '' : ' missing'}`;
          const cls = `tag ${there ? 'have' : 'missing'}`;
          const title = there ? `Has ${languageName(l)} subtitles` : `Find ${languageName(l)} subtitles`;
          return manage ? <button key={l} class={cls} title={title} onClick={() => setOpen(there ? {} : { find: l })}>{text}<Icon name="right" size={14} /></button>
            : <span key={l} class={cls}>{text}</span>;
        })}
        {manage && <button class="tag" onClick={() => setOpen({})}><Icon name="subtitle" size={14} />Subtitles</button>}
        {!checked && wanted.length > 0 && <span class="muted small">Subtitles not checked yet</span>}
      </div>
      {open && <Subtitles f={f} find={open.find} wanted={wanted} canFind={canFind} onClose={() => setOpen(null)} reload={reload} />}
    </div>
  );
}

// ------------------------------------------------------------ Manual search

const sorters = {
  score: (a, b) => (a.rejected.length > 0) - (b.rejected.length > 0) || b.score - a.score,
  seeders: (a, b) => b.seeders - a.seeders,
  size: (a, b) => b.size - a.size,
};

function Releases({ mediaId, title, season, episode, onClose, onGrab }) {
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
    const current = data.current;
    const rejection = r.rejected.length ? `This release was rejected: ${r.rejected.join(', ')}.` : '';
    let replace = false;
    if (current) {
      replace = await ask({
        title: current > 1 ? `You already have ${current} files` : 'You already have a file',
        text: `${rejection} Replacing removes ${current > 1 ? 'them' : 'it'} once the new download is in the library. With both, you choose a version in Jellyfin.`.trim(),
        options: [{ label: `Replace the current ${current > 1 ? 'files' : 'file'}`, value: true, kind: 'primary' }, { label: 'Keep both', value: false }],
      });
      if (replace === null) return;
    } else if (rejection && !await ask({ title: 'Download this rejected release?', text: rejection, options: [{ label: 'Download anyway', value: true, kind: 'primary' }] })) return;
    setErr(null);
    try {
      await api.post(`/media/${mediaId}/grab`, { release: r, season, episode, replace });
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
  const label = episode ? `, ${epCode(season, episode)}` : season ? `, season ${season}` : '';
  return (
    <Modal title="Pick download" about={`${title}${label}`} class="picker releases-picker" onClose={onClose}>
      <div class="picker-list">
      <form class="release-tools" onSubmit={(e) => { e.preventDefault(); setQ(text.trim()); }}>
        <input type="search" aria-label="Custom search text" placeholder="Custom search text (optional)" value={text} onInput={(e) => setText(e.currentTarget.value)} />
        <button type="submit">Search</button>
        <select aria-label="Sort" value={sort} onChange={(e) => setSort(e.currentTarget.value)}>
          <option value="score">Best first</option>
          <option value="seeders">Most seeders</option>
          <option value="size">Largest</option>
        </select>
        {data && <Switch label={`Show rejected (${rejected})`} checked={showRejected} onChange={setShowRejected} />}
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
            <button onClick={() => grab(r)}>Download</button>
          </div>
        ))}
        {data && !list.length && words.length > 0 && shown.length > 0 && <p class="muted">No results match “{filter.trim()}”.</p>}
        {data && !list.length && !(words.length > 0 && shown.length > 0) && <p class="muted">Nothing good enough found.{rejected > 0 && !showRejected ? ` ${rejected} were rejected; switch on “Show rejected” to see why.` : ''}</p>}
      </div>
      </div>
    </Modal>
  );
}
