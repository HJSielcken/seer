// This week: what lands when, then Discover: what is popular to request.
import { useEffect, useState } from 'preact/hooks';
import { api, can, img } from './api.js';
import { useFetch, useList, useParam, usePatience, usePhone } from './hooks.js';
import { Badge, Error, HitCard, Scroller, Seg, Skeleton, Thumb } from './components.jsx';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { Track, trackOf } from './activity.jsx';
import { PlayerButton } from './play-on.jsx';
import { ContinueWatching, useContinue } from './watching.jsx';
import { requested, RequestSeries } from './monitor.jsx';
import { strings } from './strings.js';
import { addDays, clock, dlEpisodes, downloadOf, epCode, finish, finishText, haveLabel, inTrouble, iso, isPaused, progressLabel } from './format.js';

export const entryLabel = (e) => e.kind === 'episode'
  ? (e.episodes > 1 ? `${epCode(e.season)} · ${e.episodes} episodes` : `${epCode(e.season, e.episode)}${e.episodeTitle ? ` · ${e.episodeTitle}` : ''}`)
  : e.kind === 'digital' ? 'Digital / Blu-ray release' : 'In cinemas';

// Coming is how far the download d of an entry is, along the bottom of its
// card. In a column of the week there is only room for short words.
function Coming({ e, d }) {
  const list = useList();
  const t = finish(d);
  const label = !list && t && iso(t) !== iso(new Date()) && !isPaused(d) ? `${t.toLocaleDateString('en-GB', { weekday: 'short' })} ${clock(t)}` : finishText(d);
  return <Track {...trackOf(d)} label={label} text={progressLabel(e, d, !list)} />;
}

function Slot({ href, poster, time, title, sub, live, held, state, bar }) {
  return (
    <a class={`slot ${live ? 'live' : ''} ${held ? 'held' : ''} ${bar ? 'with-bar' : ''}`} href={href}>
      {poster && <img src={img(poster)} alt="" loading="lazy" />}
      <span class="slot-text">
        {time && <b class="slot-time">{time}</b>}
        <strong>{title}</strong>
        <span class="small muted">{sub}</span>
        {state}
      </span>
      {bar}
    </a>
  );
}

// Week draws the seven days. What follows it (children) waits until they are
// filled in, so it isn't pushed down.
function Week({ tools, children }) {
  const start = new Date();
  const days = Array.from({ length: 7 }, (_, i) => addDays(start, i));
  const first = iso(days[0]);
  const { data, error } = useFetch(`/calendar?from=${first}&to=${iso(days[6])}`, 60000, { keep: true });
  const { data: dls, error: dlError } = useFetch(can('manage_downloads') ? '/downloads?status=downloading,queued' : null, 10000);
  const entries = data?.entries || [];
  // What comes today and downloads now is one card.
  const coming = new Map(entries.filter((e) => e.date === first).map((e) => [e, downloadOf(e, dls || [])]));
  const running = (dls || []).filter((d) => ![...coming.values()].includes(d)).map((d) => ({ d, t: finish(d) }));
  const on = (k) => running.filter(({ t }) => (t ? iso(t) === k : k === first)).sort((a, b) => (a.t || Infinity) - (b.t || Infinity));
  const ready = usePatience() || ((data || error) && (dls || dlError || !can('manage_downloads')));
  // In a list, today comes in full and each day after it keeps to a few lines.
  const list = useList();
  return (
    <>
      <div class="page-head week-head"><h1>{strings.home.thisWeek}</h1>{tools}</div>
      <Error error={error} />
      <div class="week">
        {days.map((d, i) => {
          const k = iso(d);
          const live = ready ? on(k) : [];
          const items = ready ? entries.filter((e) => e.date === k) : [];
          const shown = list && i > 0 ? items.slice(0, live.length ? 1 : 2) : items;
          return (
            <div key={k} class={`week-day ${i === 0 ? 'today' : ''} ${live.length + items.length ? '' : 'empty'}`}>
              <h2>{d.toLocaleDateString('en-GB', { weekday: 'short' })} <span>{d.getDate()}</span></h2>
              {live.slice(0, 4).map(({ d: x }, j) => (
                <Slot key={'d' + x.id} live held={isPaused(x) || (inTrouble(x) && !finish(x))} href={`#/media/${x.mediaId}`} poster={(j < 2 || (list && i > 0)) && x.posterPath} time={finishText(x).replace('Tomorrow ', '')}
                  title={x.mediaTitle || x.title} sub={[dlEpisodes(x), `${Math.floor(x.progress * 100)}%`].filter(Boolean).join(', ')} />
              ))}
              {live.length > 4 && <a class="small" href="#/downloads">{live.length - 4} more in Downloads</a>}
              {shown.map((e, j) => (
                <Slot key={j} href={`#/media/${e.mediaId}`} poster={e.posterPath} title={e.title} sub={entryLabel(e)} bar={coming.get(e) && <Coming e={e} d={coming.get(e)} />}
                  state={e.hasFile && coming.get(e) ? <span class="small">{haveLabel(e)}</span> : e.hasFile ? <Badge status="available" /> : !e.monitored && !coming.get(e) ? <span class="small muted">Auto-download off</span> : null} />
              ))}
              {shown.length < items.length && <a class="small" href="#/calendar">{items.length - shown.length} more in the calendar</a>}
              {!ready && <span class="slot skel" />}
              {ready && !live.length && !items.length && <p class="muted small">{data ? 'Nothing planned' : ''}</p>}
            </div>
          );
        })}
      </div>
      {ready && children}
    </>
  );
}

const FIRST = 10; // so many of the ranked titles show at first

function Ranked({ row, reload }) {
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState(null);
  const [series, setSeries] = useState(null); // choosing what to request of it
  const request = async (r) => {
    setBusy(r.tmdbId);
    try {
      await api.post('/requests', { type: r.type, tmdbId: r.tmdbId, seasons: [] });
      toast(requested());
      await reload();
    } catch (e) { toast(e.message, true); }
    setBusy(null);
  };
  return (
    <>
      <ol class="ranked">
        {row.results.slice(0, all ? undefined : FIRST).map((r, i) => (
          <li key={r.type + r.tmdbId}>
            <b class="rank">{i + 1}</b>
            <a class="rank-main" href={`#/tmdb/${r.type}/${r.tmdbId}`}>
              <Thumb path={r.posterPath} />
              <span><strong>{r.title}</strong><span class="muted small">{[r.year, r.voteAverage ? `★ ${r.voteAverage.toFixed(1)}` : null].filter(Boolean).join(' · ')}</span></span>
            </a>
            {r.status ? <Badge status={r.status} /> : can('request') && (
              <button disabled={busy === r.tmdbId} aria-label={`Request ${r.title}`} onClick={() => (r.type === 'movie' ? request(r) : setSeries(r))}><Icon name="plus" size={16} />Request</button>)}
          </li>
        ))}
      </ol>
      {series && <RequestSeries tmdbId={series.tmdbId} title={series.title} onClose={() => setSeries(null)} onDone={async (msg) => { await reload(); setSeries(null); toast(msg); }} />}
      {row.results.length > FIRST && <button class="plain" onClick={() => setAll(!all)}>{all ? `Show the first ${FIRST}` : `Show all ${row.results.length}`}</button>}
    </>
  );
}

const popular = (type) => `/discover/home?type=${type}`;

// usePreload has the other type at hand, with the posters you see first, so
// switching to it shows it at once.
function usePreload(type) {
  const { data } = useFetch(type && popular(type), 300000);
  const phone = usePhone();
  useEffect(() => {
    if (!data) return;
    const [ranked, next] = data.map((row) => row.results);
    const load = (hits, size) => hits?.forEach((r) => { if (r.posterPath) new Image().src = img(r.posterPath, size); });
    load(ranked?.slice(0, FIRST), 'w92');
    if (!phone) load(next?.slice(0, 8)); // on a phone it is further down
  }, [data, phone]);
}

export function Home() {
  // Without a type in the address it is what you looked at last.
  const [last] = useState(localStorage.getItem('discoverType') || 'movie');
  const [given, setType] = useParam('type', null);
  const type = given ?? last;
  const pick = (t) => {
    if (!given) history.replaceState(history.state, '', `#/?type=${type}`); // for Back
    setType(t);
    localStorage.setItem('discoverType', t);
  };
  const going = useContinue();
  const { data, error, reload } = useFetch(popular(type), 300000, { keep: true });
  usePreload(data && (type === 'movie' ? 'tv' : 'movie')); // after what you look at
  return (
    <section class="full home">
      <ContinueWatching {...going} />
      <Week tools={!going.data?.length && !(going.loading && can('watch')) && <PlayerButton />}>
        <div class="page-head discover-head">
          <h1>{strings.home.discover}</h1>
          <Seg label="Type" value={type} onChange={pick} options={[['movie', 'Movies'], ['tv', 'Series']]} />
        </div>
        <Error error={error} />
        {!data && !error && <><h3>&nbsp;</h3><Skeleton kind="ranked" n={FIRST} /></>}
        {data?.map((row, i) => (
          <div class="row-section" key={row.key}>
            <h3>{row.title}</h3>
            {i === 0 ? <Ranked row={row} reload={reload} /> : <Scroller name={row.key}>{row.results.map((r) => <HitCard key={r.type + r.tmdbId} r={r} />)}</Scroller>}
          </div>
        ))}
      </Week>
    </section>
  );
}
