// The page of a title: what seer does with it and has of it, then everything
// TMDB knows about it.
import { Fragment } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import { api, img, bytes, can } from './api.js';
import { hero, playPath } from './ahead.js';
import { cached, clearCache, isTitle, useFetch, usePatience, useWide, useParam } from './hooks.js';
import { asInSettings, BackButton, betterChoices, BetterDialog, Error, ExtLinks, HitCard, isLeftAlone, Poster, QualityDialog, qualityName, Scroller, SectionToggle, Skeleton, Seg, statusLabel } from './components.jsx';
import { pages, useCommands } from './commands.js';
import { ask, toast } from './dialog.jsx';
import { DownloadList } from './activity.jsx';
import { TitleHistory } from './history.jsx';
import { useFavoriteItem } from './favorite.js';
import { setHidden, useHidden } from './hidden.jsx';
import { Icon } from './icons.jsx';
import { FileDetails } from './file-details.jsx';
import { JellyfinFile, ManageFiles, MoveFiles, MoveHere } from './files.jsx';
import { SubtitleDialog, TitleFiles, subtitlesOf } from './title-files.jsx';
import { Menu } from './menu.jsx';
import { MonitorSeries, regularSeasons, requested, RequestSeries, SeasonList } from './monitor.jsx';
import { canReport, Report, TitleProblems } from './problems.jsx';
import { Collection } from './collection.jsx';
import { Releases } from './releases.jsx';
import { MissingSearch } from './missing-search.jsx';
import { personHref } from './person.jsx';
import { canStream, StreamNumber, StreamPicker, StreamSeasons, StreamTag, takeAsked } from './streams.jsx';
import { firstToStream, isStreamable, nextToStream } from './streaming.js';
import { play, useCanCast } from './play-on.jsx';
import { clock } from './playing.js';
import { isSeen, left, setWatched, WatchedPart, watchedOf } from './watching.jsx';
import { requestPart, useMyRequests, withdraw } from './withdraw.jsx';
import { ago, canSearch, comingEpisodes, day, epCode, fileTitle, finish, finishAt, isLive, nextToCome, plural, today } from './format.js';
import { fill, strings } from './strings.js';

// Action is a button on a title, or a link that looks like one.
function Action({ a, primary, busy }) {
  const cls = primary ? 'primary' : a.wide ? 'wide' : '';
  const inside = <><Icon name={a.icon} size={16} />{a.label}</>;
  return a.href
    ? <a class={`button ${cls}`} href={a.href} {...(a.href.startsWith('#') ? {} : { target: '_blank', rel: 'noreferrer' })}>{inside}</a>
    : <button class={cls} disabled={busy || a.off} title={a.hint} onClick={a.run}>{inside}</button>;
}

const newTab = (href) => () => window.open(href, '_blank', 'noreferrer');

// Back goes to the page you came from. Opened from an email there is none, and
// it leads to the library or to search.
export function Back({ from, known }) {
  const path = (from || (known ? '/library' : '/search')).split('?')[0];
  const label = isTitle(path) ? 'Back' : pages.find((p) => p.path !== '/' && path.startsWith(p.path))?.label || (path === '/' ? pages[0].label : 'Back');
  return (
    <BackButton label={label === 'Back' ? label : `Back to ${label}`} href={`#${from || path}`}
      onClick={(e) => { if (from && !e.ctrlKey && !e.metaKey && !e.shiftKey) { e.preventDefault(); history.back(); } }} />
  );
}

// TitlePage is a movie or series: picture, poster and heading, then the rest.
// With side, the facts stand in a column on the right that stays in view.
function TitlePage({ back, tools, poster, backdrop, title, year, head, side, children }) {
  return (
    <section class="full title-page">
      {backdrop ? <div class="banner">{back}{tools}<img class="backdrop" src={hero(backdrop)} alt="" /></div> : tools ? <div class="title-tools">{back}{tools}</div> : back}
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
      <Scroller name="cast" class="people">
        {cast.map((c) => (
          <a class="person" key={c.name + c.character} href={personHref(c.id, 'acting')}>
            {c.profile_path ? <img src={img(c.profile_path, 'w185')} alt="" loading="lazy" /> : <div class="initial" aria-hidden="true">{c.name[0]}</div>}
            <strong class="small">{c.name}</strong>
            <span class="muted small">{c.character}</span>
          </a>
        ))}
      </Scroller>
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

// Directors names who made it, each a link to their page.
function Directors({ list }) {
  const [before, after] = strings.title.directedBy.split('{names}');
  return <span>{before}{list.map((d, i) => <Fragment key={d.id}>{i > 0 && ', '}<a href={personHref(d.id, 'directing')}>{d.name}</a></Fragment>)}{after}</span>;
}

// Facts is what TMDB says about a title. dates are the release dates seer goes
// by and episodes the ones it has or waits for, when it knows the title.
function Facts({ item, type, dates, episodes }) {
  const r = item.rich || {};
  const next = nextToCome(item, episodes);
  const facts = [
    item.vote_average ? `★ ${item.vote_average.toFixed(1)} (${item.vote_count})` : null,
    r.certification,
    item.runtime ? `${Math.floor(item.runtime / 60)} h ${item.runtime % 60} min` : null,
    item.episode_run_time?.[0] ? `${item.episode_run_time[0]} min an episode` : null,
    item.number_of_seasons ? `${plural(item.number_of_seasons, 'season')}, ${plural(item.number_of_episodes, 'episode')}` : null,
    item.status,
    item.networks?.map((n) => n.name).join(', '),
    r.directedBy?.length ? <Directors key="directors" list={r.directedBy} /> : null,
    item.original_language && item.original_language !== 'en' ? `Language: ${item.original_language}` : null,
  ].filter(Boolean);
  return (
    <>
      <p class="facts">{facts.map((f) => <span key={f.key || f}>{f}</span>)}</p>
      {item.genres?.length > 0 && <p class="genres">{item.genres.map((g) => g.name).join(', ')}</p>}
      {type === 'movie' && <ReleaseDates {...(dates || { cinema: item.release_date, digital: item.digitalRelease, physical: item.physicalRelease })} />}
      {next && <p>{fill(next.airDate === today() ? strings.title.nextEpisodeToday : strings.title.nextEpisode, { episode: epCode(next.season, next.episode), day: day(next.airDate) })}</p>}
    </>
  );
}

const epLabels = { have: 'Ready', downloading: 'Downloading', future: 'Not out yet', tba: 'No date yet', searching: 'Searching', notfound: 'Not found yet', skipped: 'Not downloaded', partial: strings.status.partial };

// summary says what the badge and the seasons don't, or nothing.
function summary(m, active, releases) {
  if (['pending', 'declined'].includes(m.status)) return '';
  const next = active.map(finish).filter(Boolean).sort((a, b) => a - b)[0];
  if (m.type === 'movie') {
    if (active.length) return next ? fill(strings.title.readyAt, { time: finishAt(next, 'around') }) : '';
    if (m.status === 'available' || !m.monitored || !releases?.searchFrom) return '';
    return fill(releases.estimated ? strings.title.searchStartsLatest : strings.title.searchStarts, { day: day(releases.searchFrom) });
  }
  const text = [
    m.episodeFiles || (m.monitored && m.episodeCount) ? fill(strings.title.have, { have: m.episodeFiles, episodes: plural(m.episodeCount, 'episode') }) : null,
    next ? fill(strings.title.nextReadyAt, { time: finishAt(next) }) : null,
  ].filter(Boolean).join(' · ');
  return text.charAt(0).toUpperCase() + text.slice(1);
}

// statusLine is how a title is doing, in the place where Watch says how far you
// are: "Ready, 2 of 2 episodes". more is what summary says.
const statusLine = (m, more) => `${more ? fill(strings.title.statusLine, { status: statusLabel(m.status), more: more.charAt(0).toLowerCase() + more.slice(1) }) : statusLabel(m.status)}${isLeftAlone(m) ? strings.title.autoOff : ''}`;

// useTitle loads both halves of a title: media is what seer has of it (null
// when it isn't in the library), tmdb everything else. One doesn't wait for
// the other, and the library half works without TMDB.
function useTitle({ mediaId, type, tmdbId }) {
  // The last answer may tell already, so a page you come back to is complete at once and keeps its place.
  const [known, setKnown] = useState(mediaId || cached(`/tmdb/${type}/${tmdbId}`)?.library?.media.id || null);
  const media = useFetch(known ? `/media/${known}` : null, 5000);
  const m = media.data?.media;
  const kind = type || m?.type;
  const number = tmdbId || m?.tmdbId;
  const tmdb = useFetch(kind ? `/tmdb/${kind}/${number}` : null, 30000);
  // Without TMDB's answer the library itself tells whether the title is in it.
  const lost = !!tmdb.error && !tmdb.data && !known;
  const library = useFetch(lost ? '/library?hidden=1' : null);
  const found = tmdb.data ? tmdb.data.library?.media.id : library.data?.find((x) => x.type === kind && x.tmdbId === number)?.id;
  useEffect(() => { if (found) setKnown(found); }, [found]);
  const play = useFetch(playPath(known), 30000);
  const patient = !usePatience();
  const veryPatient = !usePatience(4000);
  const has = m?.hasFile || m?.episodeFiles > 0;
  const loading = known || found ? !media.data : !tmdb.data;
  const waiting = (!tmdb.data && !tmdb.error && patient) || (!!playPath(known) && !play.data && !play.error && (has ? veryPatient : patient));
  const start = useRef(null);
  if (!loading && !waiting) start.current ??= play.data?.next ? 'watch' : 'manage';
  return {
    data: media.data, m, item: tmdb.data?.movie || tmdb.data?.show, type: kind, tmdbId: number, tmdbError: tmdb.error,
    error: known ? media.error : lost && !library.loading ? tmdb.error : null,
    loading: loading || !start.current, start: start.current,
    playable: play.data, reloadPlayable: play.reload,
    reload: () => Promise.all([media.reload(), tmdb.reload()]),
  };
}

export function Title({ from, ...at }) {
  const { data, m, item, type, tmdbId, tmdbError, error, loading, start, playable, reloadPlayable, reload } = useTitle(at);
  const id = m?.id;
  const [manual, setManual] = useState(null); // {season, episode}
  const [managing, setManaging] = useState(null); // {what: move or delete, files, done}
  const [subtitles, setSubtitles] = useState(null); // {f, what}: the dialog that is open for a file
  const [looking, setLooking] = useState(null); // the file whose details are open
  const [bringing, setBringing] = useState(false); // the file here from another title
  const [choosing, setChoosing] = useState(false); // what to monitor of a series
  const [requesting, setRequesting] = useState(false); // what to request of a series
  const [settingQuality, setSettingQuality] = useState(null); // {about, path, value, inSettings}: of the title, a season or an episode
  const [settingBetter, setSettingBetter] = useState(false);
  const [reporting, setReporting] = useState(false);
  const [streaming, setStreaming] = useState(null); // {season, episode, at}: what to choose a torrent for
  const [trailer, setTrailer] = useState(false);
  const [open, setOpen] = useState({});
  const [busy, setBusy] = useState(false);
  const wide = useWide();
  const hidden = useHidden(type, tmdbId);
  const favorite = useFavoriteItem(m, m && (m.hasFile || m.episodeFiles > 0));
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
  const search = () => run(async () => { await api.post(`/media/${id}/search`); setTimeout(reload, 5000); return `Searching for ${title}.`; });
  const monitor = () => {
    if (type === 'tv' && !m.monitored) { setChoosing(true); return; }
    run(async () => { await api.patch(`/media/${id}`, { monitored: !m.monitored }); });
  };
  const monitorSeries = (choice) => run(async () => {
    await api.patch(`/media/${id}`, { monitored: true, ...(Array.isArray(choice) ? { seasons: choice } : choice === 'before' ? {} : { monitor: choice }) });
    setChoosing(false);
  });
  const monitorSeason = (sn, monitored) => run(async () => { await api.patch(`/media/${id}/seasons/${sn}`, { monitored }); });
  const monitorEpisode = (e, monitored) => run(async () => { await api.patch(`/media/${id}/episodes/${e.id}`, { monitored }); });
  const setQuality = (resolutions) => run(async () => { await api.patch(settingQuality.path, { resolutions }); return strings.quality.saved; });
  const setBetter = (upgrades) => run(async () => { await api.patch(`/media/${id}`, { upgrades }); return strings.better.saved; });
  const remove = async () => {
    const w = strings.title;
    const text = [w.removeText, active.length > 0 && fill(w.removeCancels, { downloads: plural(active.length, 'download') })].filter(Boolean).join(' ');
    if (!await ask({ title: fill(w.removeSure, { title }), text, options: [{ label: strings.common.remove, value: true, kind: 'delete' }] })) return;
    try { await api.del(`/media/${id}`); clearCache(); location.hash = '#/library'; } catch (e) { toast(e.message, true); }
  };
  const addOnly = () => run(async () => { await api.post('/library', { type, tmdbId }); return `${title} added to the library.`; });
  // With auto-approve a request starts right away, otherwise it waits.
  const requestNow = (seasons) => run(async () => { await api.post('/requests', { type, tmdbId, seasons }); return requested(); });
  const request = () => (type === 'tv' ? setRequesting(true) : requestNow([]));

  const { episodes = [], downloads = [], files = [], subtitleLanguages = [], canFindSubtitles, releases, search: state } = data || {};
  const pick = (season, episode) => setManual({ season, episode });
  const pending = (waiting || []).filter((r) => m && r.mediaId === id);
  const whole = (r) => !r.seasons?.length && ['', 'all'].includes(r.monitor);
  const isWaiting = (sn) => pending.some((r) => whole(r) || r.seasons?.includes(sn));

  const seasons = [...new Set(episodes.map((e) => e.season))].sort((a, b) => (a === 0) - (b === 0) || a - b);
  const now = today();
  const active = downloads.filter(isLive);
  const downloading = comingEpisodes(downloads);
  const epState = (e) => {
    if (e.hasFile) return 'have';
    if (downloading.has(`${e.season}/${e.episode}`)) return 'downloading';
    if (!e.airDate) return 'tba';
    if (e.airDate > now) return 'future';
    return e.monitored && m.monitored ? 'searching' : 'skipped';
  };
  // How the search for what is missing stands: of a movie, or of a season.
  const missing = type === 'movie' ? ['wanted', 'notfound', 'space'].includes(m?.status) : episodes.some((e) => e.season > 0 && epState(e) === 'searching');
  const outcome = (sn) => state?.outcomes?.find((o) => o.season === sn);
  const isBusy = !!state?.busy;
  const notFound = (e) => !isBusy && epState(e) === 'searching' && !!outcome(e.season)?.episodes.includes(e.episode);
  // The label of a season: what is going on, else what you have of what is out.
  // What nobody asked for has none, and neither has such an episode.
  const seasonLabel = (eps) => {
    const is = (st) => eps.some((e) => epState(e) === st);
    if (is('downloading')) return 'downloading';
    if (is('searching')) return eps.every((e) => epState(e) !== 'searching' || notFound(e)) ? 'notfound' : 'searching';
    if (is('have')) return is('skipped') ? 'partial' : 'have';
    return is('skipped') ? '' : ['future', 'tba'].find(is);
  };
  const seasonMissing = (sn) => sn > 0 && episodes.some((e) => e.season === sn && epState(e) === 'searching');
  const moviePick = type === 'movie' && missing && !isBusy && !state?.space && outcome(0)?.found > 0;
  // Search now only looks for what is missing, so it hides when nothing is.
  const searchable = m && manage && canSearch(data);
  const canManageFiles = manage && (files.length > 0 || m?.hasFile || episodes.some((e) => e.hasFile));
  // Who manages the library monitors. Others request what isn't here, isn't
  // looked for, and wasn't asked for yet.
  const running = !!item?.next_episode_to_air || item?.status === 'Returning Series';
  const more = !m || (type === 'movie' ? !m.monitored && m.status !== 'available'
    : !m.monitored || episodes.some((e) => e.season > 0 && !e.hasFile && !e.monitored) || (running && m.newEpisodes !== 'episodes'));
  const canRequest = can('request') && !(m && manage) && more && !own.some(whole);
  const requestLabel = m?.monitored || own.length ? 'Request more' : 'Request';
  const review = can('manage_requests') && pending.length > 0;

  // What can be played, and where you are in it.
  const progress = (e) => playable?.items.find((x) => x.season === e.season && x.episode === e.episode);
  const next = playable?.next;
  const toPlay = next && `${next.position ? 'Resume' : 'Play'}${type === 'tv' ? ` ${epCode(next.season, next.episode)}` : ''}`;
  const watch = (e, at) => () => play(id, e, at);
  const mark = (watched, part) => async () => { try { await setWatched(id, watched, part); reloadPlayable(); } catch (e) { toast(e.message, true); } };
  const seen = playable?.items.length > 0 && playable.items.every(isSeen);
  const castable = useCanCast();
  const watching = next && (can('watch') || castable);
  // Who manages the library has two views of it: to watch, and to manage.
  const [view, setView] = useParam('view', start || 'watch', { replace: true });
  const split = watching && manage;
  const toWatch = watching && (!split || view !== 'manage');
  const toManage = !toWatch;
  // What the library lacks can be streamed. The player comes back here for another torrent.
  const streams = canStream();
  const toStream = streams && (type === 'movie' ? !next && !m?.hasFile && {} : m ? nextToStream(episodes, playable?.items) : firstToStream(item?.seasons));
  const stream = (e) => () => setStreaming({ season: e.season, episode: e.episode });
  const streamPart = (e) => fill(strings.stream.part, { part: epCode(e.season, e.episode) });
  useEffect(() => { if (tmdbId) { const x = takeAsked(type, tmdbId); if (x) setStreaming(x); } }, [type, tmdbId]);
  // Jellyfin has this movie, but seer lists no file: ask where it is.
  const lost = manage && type === 'movie' && m?.hasFile && data && !files.length;
  // Which files are gone, and what only Jellyfin knows of.
  const { data: found, reload: findAgain } = useFetch(lost || (toManage && canManageFiles) ? `/media/${id}/files` : null);
  const theirs = lost && found?.jellyfin;
  useEffect(() => { if (lost && found?.files.length) reload(); }, [lost, found]);

  // To watch, only what can be played or streamed is listed. The rest is under Manage, or behind Request.
  const canStreamIt = (e) => streams && isStreamable(e) && !progress(e);
  const shown = toWatch ? episodes.filter((e) => progress(e) || canStreamIt(e)) : episodes;
  const shownSeasons = seasons.filter((sn) => shown.some((e) => e.season === sn));
  // Usually one file. With more versions of a movie or an episode, the size tells them apart.
  const ofFiles = (list) => (!manage ? [] : [...subtitlesOf(list, setSubtitles), ...list.map((f) => ({ label: strings.fileDetails.title, icon: 'info', hint: list.length > 1 ? bytes(f.size) : undefined, words: 'media info codec', run: () => setLooking(f) }))]);
  // Those with lead are buttons, the first of them the big one. What you need
  // less often is in the menu.
  const actions = m || item ? [
    toWatch && { label: toPlay, icon: 'play', words: 'watch start', lead: true, hint: next.position ? `From ${clock(next.position)}` : undefined, run: watch(next) },
    toWatch && next.position > 0 && { label: 'Play from the start', icon: 'play', run: watch(next, 0) },
    toWatch && can('watch') && playable.own && (seen ? { label: 'Mark as not watched', icon: 'x', run: mark(false) } : { label: type === 'tv' ? 'Mark all as watched' : 'Mark as watched', icon: 'check', run: mark(true) }),
    (toWatch || !split) && links?.jellyfin && { label: 'Open in Jellyfin', icon: 'link', words: 'watch play', lead: !watching, href: links.jellyfin },
    review && { label: pending.length > 1 ? 'Review requests' : 'Review request', icon: 'requests', words: 'approve decline', lead: true, href: '#/requests?show=pending' },
    canRequest && { label: requestLabel, icon: 'plus', lead: true, run: request },
    toStream && (toWatch || !split) && { label: type === 'tv' ? streamPart(toStream) : strings.stream.title, icon: 'play', words: 'watch torrent stream', lead: true, calm: true, wide: true, run: stream(toStream) },
    searchable && toManage && { label: strings.title.downloadNow, icon: 'search', words: 'search find missing', lead: true, off: isBusy, run: search },
    m && manage && toManage && { label: `Turn ${m.monitored ? 'off' : 'on'} auto-download`, icon: 'activity', words: 'monitor unmonitor', lead: true, auto: true, run: monitor },
    m && manage && toManage && type === 'movie' && { label: 'Pick download', icon: 'list', words: 'choose release manual search by hand', lead: !moviePick, hidden: moviePick, calm: true, run: () => pick(0, 0) },
    !m && manage && { label: 'Add to library', icon: 'library', words: 'track', lead: true, calm: true, run: addOnly },
    (toWatch || !split) && rich.trailer && { label: 'Trailer', icon: 'play', lead: true, calm: true, trailer: true },
    m && manage && toManage && { label: strings.quality.title, icon: 'settings', hint: m.resolutions?.length ? qualityName(m.resolutions) : asInSettings(data.defaultResolutions), words: 'resolution', run: () => setSettingQuality({ about: title, path: `/media/${id}`, value: m.resolutions, inSettings: data.defaultResolutions?.length ? fill(strings.quality.now, { quality: qualityName(data.defaultResolutions) }) : '' }) },
    m && manage && toManage && { label: strings.better.title, icon: 'up', hint: betterChoices[m.upgrades || ''][0], words: 'upgrade replace', run: () => setSettingBetter(true) },
    ...(type === 'movie' ? ofFiles(files) : []),
    m && canReport(m, episodes) && { label: 'Report a problem', icon: 'warn', words: 'audio subtitles video broken', run: () => setReporting(true) },
    favorite,
    hidden !== undefined && { label: hidden ? strings.hidden.unhide : strings.hidden.hide, icon: hidden ? 'eye' : 'hide', words: 'blocklist hidden', run: () => setHidden({ type, tmdbId, title }, !hidden) },
    ...(m && manage ? [] : own.map((r) => ({ label: `Withdraw request${own.length > 1 && requestPart(r) ? ` for ${requestPart(r)}` : ''}`, icon: 'x', danger: true, run: async () => { await withdraw(r); reloadAll(); } }))),
    m && manage && toManage && { label: strings.title.remove, icon: 'trash', danger: true, words: 'delete', run: remove },
  ].filter(Boolean) : [];
  const buttons = actions.filter((a) => a.lead);
  const others = actions.filter((a) => !a.lead && !a.hidden);

  useCommands([
    ...actions.filter((a) => !a.trailer).map((a) => (a.items ? { ...a.items[0], label: a.label } : a)).map((a) => ({ ...a, label: a.label === 'Open in Jellyfin' ? a.label : `${a.label}: ${title}`, run: a.run || (a.href.startsWith('#') ? () => { location.hash = a.href; } : newTab(a.href)) })),
    canManageFiles && { label: 'Manage files', icon: 'trash', words: 'delete move movie series season episode disk space', run: () => { setView('manage'); setTimeout(() => document.querySelector('.files-section')?.scrollIntoView({ block: 'start' }), 100); } },
    rich.trailer && { label: trailer ? 'Close the trailer' : 'Play the trailer', icon: 'play', run: () => setTrailer(!trailer) },
  ]);

  const back = <Back from={from} known={!!at.mediaId} />;
  if (error && !data) return <section>{back}<Error error={error} /></section>;
  if (loading) return <Skeleton kind="title" />;

  const nextEpisode = next && episodes.find((e) => e.season === next.season && e.episode === next.episode);
  const nextName = next && `${epCode(next.season, next.episode)}${nextEpisode?.title ? ` ${nextEpisode.title}` : ''}`;
  const lead = m && summary(m, active, releases);
  // A series that is off keeps what its seasons were set to, but does nothing with it.
  const isOn = (e) => m.monitored && e.monitored;
  // Until you choose, the season you are watching is open. To manage, one with
  // something going on comes first.
  const lively = toManage ? [...seasons].reverse().find((sn) => episodes.some((e) => e.season === sn && ['downloading', 'searching'].includes(epState(e)))) : null;
  const openByDefault = lively ?? (next && type === 'tv' && playable.items.some((x) => x.played || x.position) ? next.season : null) ?? (shownSeasons.length === 1 ? shownSeasons[0] : null);
  const about = (
    <>
      {item ? <Facts item={item} type={type} dates={releases} episodes={episodes} /> : releases && <ReleaseDates {...releases} />}
      <Providers p={rich.providers} />
      <ExtLinks links={links} />
    </>
  );
  // The quality of a season or an episode, which follows what is above it unless it has its own.
  const ofSeries = m?.resolutions?.length ? m.resolutions : data?.defaultResolutions || [];
  const ofSeason = (sn) => data.seasonResolutions?.[sn] || [];
  const qualityItem = (about, path, value, follows, now) => ({ label: strings.quality.title, icon: 'settings', hint: value?.length ? qualityName(value) : asInSettings(follows),
    run: () => setSettingQuality({ about: `${title}, ${about}`, path: `/media/${id}/${path}`, value, inSettings: follows.length ? fill(now, { quality: qualityName(follows) }) : '' }) });
  const seasonActions = (sn, eps) => {
    const monitored = eps.some(isOn);
    const mine = eps.filter(progress);
    const done = mine.length > 0 && mine.every((e) => isSeen(progress(e)));
    const gettable = sn > 0 && eps.some((e) => !e.hasFile && !isOn(e));
    return [
      toWatch && playable.own && mine.length > 0 && can('watch') && { label: done ? 'Mark as not watched' : 'Mark as watched', icon: done ? 'x' : 'check', run: mark(!done, { season: sn }) },
      ...(manage && toManage ? [
      // seer doesn't look for specials.
      sn > 0 && (!monitored || gettable) && { label: monitored ? 'Auto-download all episodes' : 'Turn on auto-download', icon: 'activity', run: () => monitorSeason(sn, true) },
      monitored && { label: 'Turn off auto-download', icon: 'activity', run: () => monitorSeason(sn, false) },
      { label: 'Pick download', icon: 'list', run: () => pick(sn, 0) },
      qualityItem(sn === 0 ? 'Specials' : `Season ${sn}`, `seasons/${sn}`, ofSeason(sn), ofSeries, strings.quality.nowSeries),
      ] : []),
    ];
  };

  // Of a season that is partly on it says for how many episodes.
  const seasonState = (eps) => {
    const on = eps.filter(isOn).length;
    const part = on > 0 && eps.some((e) => !e.hasFile && !isOn(e));
    return part ? fill(strings.title.autoOnFor, { n: on }) : on ? strings.title.autoOn : strings.title.autoOff;
  };
  const fileActions = (e) => ofFiles(files.filter((f) => f.episodes.some((x) => x.season === e.season && x.episode === e.episode)));
  const episodeActions = (e) => (toManage ? monitorActions(e) : [
    progress(e) && { label: 'Play', icon: 'play', hint: progress(e).position ? `From ${clock(progress(e).position)}` : undefined, run: watch(e) },
    progress(e)?.position > 0 && { label: 'Play from the start', icon: 'play', run: watch(e, 0) },
    progress(e) && playable.own && can('watch') && { label: progress(e).played ? 'Mark as not watched' : 'Mark as watched', icon: progress(e).played ? 'x' : 'check', run: mark(!progress(e).played, { season: e.season, episode: e.episode }) },
    streamItem(e),
    ...fileActions(e),
  ]);
  const streamItem = (e) => canStreamIt(e) && { label: strings.stream.title, icon: 'play', hint: strings.stream.hint, run: stream(e) };
  const monitorActions = (e) => [
    e.season > 0 && !e.hasFile && !isOn(e) && { label: 'Turn on auto-download', icon: 'activity', run: () => monitorEpisode(e, true) },
    isOn(e) && { label: 'Turn off auto-download', icon: 'activity', run: () => monitorEpisode(e, false) },
    { label: 'Pick download', icon: 'list', run: () => pick(e.season, e.episode) },
    streamItem(e),
    qualityItem(epCode(e.season, e.episode), `episodes/${e.id}`, e.resolutions, ofSeason(e.season).length ? ofSeason(e.season) : ofSeries, strings.quality.nowSeason),
    ...fileActions(e),
  ];

  return (
    <TitlePage back={back} tools={split && <Seg label="View" value={toWatch ? 'watch' : 'manage'} onChange={setView} options={[['watch', 'Watch', 'play'], ['manage', 'Manage', 'settings']]} />} poster={m?.posterPath || item?.poster_path} backdrop={m?.backdropPath || item?.backdrop_path} title={title}
      year={m?.year || (item?.release_date || item?.first_air_date || '').slice(0, 4)}
      side={wide && (
        <>
          {m && toManage && (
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
        {m ? (toManage || m.status !== 'available') && <p class={`where ${m.status === 'declined' ? 'bad' : ''}`}>{statusLine(m, lead)}</p> : item.tagline && <p class="tagline">{item.tagline}</p>}
        {type === 'movie' && missing && <MissingSearch state={state} outcome={outcome(0)} onPick={manage && (() => pick(0, 0))} />}
        {toWatch && (next.position > 0 || seen) && (
          <div class="where">
            {next.position > 0 && <WatchedPart p={next} />}
            <span>{next.position > 0 ? [type === 'tv' && nextName, left(next)].filter(Boolean).join(', ') : 'You watched this'}</span>
          </div>
        )}
        <p class="overview">{item?.overview || m?.overview}</p>
        <div class={`actions ${type}`}>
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
        <QualityDialog about={settingQuality.about} value={settingQuality.value} inSettings={settingQuality.inSettings}
          onSave={async (v) => { await setQuality(v); setSettingQuality(null); }} onClose={() => setSettingQuality(null)} />
      )}
      {settingBetter && <BetterDialog about={title} value={m.upgrades} onSave={async (v) => { await setBetter(v); setSettingBetter(false); }} onClose={() => setSettingBetter(false)} />}
      {choosing && <MonitorSeries media={m} episodes={episodes} downloads={downloads} onChoose={monitorSeries} onClose={() => setChoosing(false)} />}
      {requesting && <RequestSeries tmdbId={tmdbId} title={title} onClose={() => setRequesting(false)} onDone={async (msg) => { await reloadAll(); setRequesting(false); toast(msg); }} />}
      {bringing && theirs && <MoveHere media={m} f={theirs} onClose={() => setBringing(false)} onDone={() => { setBringing(false); reload(); }} />}
      {managing?.what === 'delete' && <ManageFiles media={m} episodes={episodes} downloads={active.length} doomed={managing.files.map((f) => f.id)} onClose={() => setManaging(null)} reload={() => { managing.done(); reload(); findAgain(); }} />}
      {managing?.what === 'move' && <MoveFiles media={m} files={files} chosen={managing.files} onClose={() => setManaging(null)} onDone={() => { setManaging(null); managing.done(); reload(); findAgain(); }} />}

      {streaming && <StreamPicker type={type} tmdbId={tmdbId} mediaId={id} title={title} {...streaming} onClose={() => setStreaming(null)} />}
      {reporting && <Report media={m} episodes={episodes} onClose={() => setReporting(false)} />}

      {id && toManage && <TitleProblems mediaId={id} />}
      {can('manage_downloads') && active.length > 0 && (
        <><h2>Downloading</h2><DownloadList items={active} reload={reload} compact /></>
      )}

      {!m && regularSeasons(item).length > 0 && <><h2>Seasons</h2>{streams ? <StreamSeasons tmdbId={tmdbId} seasons={regularSeasons(item)} onPick={(e) => stream(e)()} /> : <SeasonList seasons={regularSeasons(item)} />}</>}
      {shownSeasons.length > 0 && (
        <>
          <h2>Seasons</h2>
          {toManage && <p class="legend small of-strip">{['have', 'downloading', 'searching', 'future', 'skipped'].map((s) => <span key={s}><i class={`cell ${s}`} />{epLabels[s === 'searching' && !isBusy ? 'notfound' : s]}</span>)}</p>}
        </>
      )}
      {shownSeasons.map((sn) => {
        const eps = episodes.filter((e) => e.season === sn);
        const listed = shown.filter((e) => e.season === sn);
        const have = eps.filter((e) => e.hasFile).length;
        const unaired = eps.filter((e) => !e.airDate || e.airDate > now).length;
        const isOpen = open[sn] ?? sn === openByDefault;
        const name = sn === 0 ? 'Specials' : `Season ${sn}`;
        // One that waits as a whole says so at the top.
        const waits = isWaiting(sn);
        const label = seasonLabel(eps);
        return (
          <div class={`season ${isOpen ? 'open' : ''}`} key={sn}>
            <div class="season-head">
              <SectionToggle open={isOpen} title={name} onToggle={() => setOpen({ ...open, [sn]: !isOpen })}
                line={toWatch ? [plural(listed.length, 'episode'), watchedOf(listed, progress)].filter(Boolean).join(', ')
                    : `${fill(strings.title.seasonState, { have, all: eps.length })}${unaired ? fill(strings.title.notOutYet, { n: unaired }) : ''}${seasonState(eps)}`}>
 {toManage && <span class="strip" aria-hidden="true">{eps.map((e) => <i key={e.id} class={`cell ${epState(e)}`} />)}</span>}
                {!waits && label && (toManage || label !== 'have') && <span class={`tag ${label}`}>{epLabels[label]}</span>}
              </SectionToggle>
              {waits && !pending.some(whole) && <span class="tag">Waiting for approval</span>}
              {!waits && !manage && can('request') && sn > 0 && eps.some((e) => !e.hasFile && !isOn(e))
                && <button disabled={busy} aria-label={`Request ${name.toLowerCase()}`} onClick={() => requestNow([sn])}><Icon name="plus" size={16} />Request</button>}
              {(toManage ? manage : eps.some(progress)) && <Menu small label={`More for ${name.toLowerCase()}`} items={seasonActions(sn, eps)} />}
            </div>
            {isOpen && toManage && seasonMissing(sn) && (
              <MissingSearch state={state} outcome={outcome(sn)}
                onPick={manage && (() => pick(sn, outcome(sn).episodes.length === 1 ? outcome(sn).episodes[0] : 0))} />
            )}
            {isOpen && (
              <div class="episodes">
                {listed.map((e) => {
                  const st = epState(e);
                  const at = progress(e);
                  const streamed = !(toManage && manage) && canStreamIt(e); // who manages has it in the menu
                  const name = e.title || `Episode ${e.episode}`;
                  return (
                    <div class={`ep ${st}`} key={e.id}>
                      {at && toWatch
                        ? <button class="ep-num ep-play" aria-label={`Play ${epCode(e.season, e.episode)} ${name}`} title={at.position ? `Go on from ${clock(at.position)}` : 'Play'} onClick={watch(e)}><b>{e.episode}</b><Icon name="play" size={20} /></button>
                        : <StreamNumber e={e} name={name} onPick={streamed && stream(e)} />}
                      <span class="ep-main"><strong>{((at && toWatch) || streamed) && <span class="ep-no">{e.episode}. </span>}{name}</strong><span class="muted small">{e.airDate ? day(e.airDate) : 'No air date'}{toWatch && at?.position > 0 && `, ${left(at)}`}</span>
                        {toWatch && at?.position > 0 && <WatchedPart p={at} />}</span>
                      {toWatch && at && isSeen(at) && <span class="seen"><Icon name="check" size={16} /><span>Watched</span></span>}
                      {streamed && toWatch ? <StreamTag onPick={stream(e)} /> : st !== 'skipped' && (toManage || st !== 'have') && <span class={`tag ${notFound(e) ? 'notfound' : st}`}>{epLabels[notFound(e) ? 'notfound' : st]}</span>}
                      {(toManage ? manage : at || streamed) && <Menu small label={`More for ${epCode(e.season, e.episode)}`} items={episodeActions(e)} />}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        );
      })}

      {toManage && (files.length > 0 || canManageFiles) && (
        <div class="files-section">
          <h2>{strings.title.files}</h2>
          <div class="files">
            {theirs && <JellyfinFile f={theirs} onMove={() => setBringing(true)} />}
            {files.length > 0 && <TitleFiles files={files} found={found} wanted={subtitleLanguages} manage={manage}
              onDetails={setLooking} onSubtitles={setSubtitles} onAct={(what, list, done) => setManaging({ what, files: list, done })} />}
            {!files.length && !theirs && found && <p>{fill(strings.files.cantFind, { title })}</p>}
          </div>
        </div>
      )}
      {subtitles && <SubtitleDialog {...subtitles} wanted={subtitleLanguages} canFind={canFindSubtitles} onClose={() => setSubtitles(null)} reload={reload} />}
      {looking && <FileDetails file={looking} title={fileTitle(title, looking)} onClose={() => setLooking(null)} />}
      {m && toManage && <><h2>{strings.title.history}</h2><TitleHistory mediaId={id} /></>}

      {m && !wide && <div class="about"><h2>About</h2>{about}</div>}
      {!item && tmdbError && <p class="muted">Cast and similar titles are not available: {tmdbError.message}</p>}
      {type === 'movie' && <Collection movieId={tmdbId} />}
      <People cast={rich.cast} />
      {[['Recommended', rich.recommendations], ['Similar', rich.similar]].map(([h, list]) => list?.length > 0 && (
        <div key={h}><h2>{h}</h2><Scroller name={h}>{list.map((x) => <HitCard key={x.tmdbId} r={{ ...x, type: x.type || type }} />)}</Scroller></div>
      ))}
    </TitlePage>
  );
}
