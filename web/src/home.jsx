// Coming up: the next titles by month, then Discover: what is popular to request.
import { useEffect, useState } from 'preact/hooks';
import { api, can, img } from './api.js';
import { useFetch, useColumns, useParam, usePatience, usePhone } from './hooks.js';
import { Badge, Error, HitCard, Scroller, Seg, Skeleton, Thumb } from './components.jsx';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { Track, trackOf } from './activity.jsx';
import { PlayerButton } from './play-on.jsx';
import { ContinueWatching, useContinue } from './watching.jsx';
import { requested, RequestSeries } from './monitor.jsx';
import { fill, strings } from './strings.js';
import { comingUp, downloadAbout } from './coming-up.js';
import { addDays, epCode, finishOn, haveLabel, iso, progressLabel, today } from './format.js';

export const entryLabel = (e) => e.kind === 'episode'
  ? (e.episodes > 1 ? `${epCode(e.season)} · ${e.episodes} episodes` : `${epCode(e.season, e.episode)}${e.episodeTitle ? ` · ${e.episodeTitle}` : ''}`)
  : e.kind === 'digital' ? 'Digital / Blu-ray release' : 'In cinemas';

const dateOf = (s) => new Date(`${s}T12:00:00`);
const DayOf = ({ date }) => (date === today() ? <>{strings.time.today}</> : <>{dateOf(date).toLocaleDateString('en-GB', { weekday: 'short' })} <span>{dateOf(date).getDate()}</span></>);
const State = ({ e, d }) => (e.hasFile && d ? <span class="small">{haveLabel(e)}</span> : e.hasFile ? <Badge status="available" />
  : !e.monitored && !d ? <span class="small muted">{strings.status.autoOff}</span> : null);

// ComingCard is a title with its picture, and along the bottom how far its
// download is. In half the width of a phone there is only room for a small time in it.
function ComingCard({ x: { date, e, d }, half }) {
  const of = e || d;
  return (
    <a class="coming-card" href={`#/media/${of.mediaId}`}>
      <h4><DayOf date={date} /></h4>
      <span class="coming-box">
        <img src={img(of.backdropPath || of.posterPath, 'w780')} alt="" loading="lazy" />
        <span class="coming-text">
          <strong>{e ? e.title : d.mediaTitle || d.title}</strong>
          <span class="small muted">{e ? entryLabel(e) : downloadAbout(d)}</span>
          {e && <State e={e} d={d} />}
        </span>
        {d && <Track {...trackOf(d)} low={half} label={finishOn(d, date)} text={e ? progressLabel(e, d, true) : undefined} />}
      </span>
    </a>
  );
}

const ComingRow = ({ x: { date, e } }) => (
  <a class="coming-row" href={`#/media/${e.mediaId}`}>
    <Thumb path={e.posterPath} />
    <span class="grow"><strong>{e.title}</strong><span class="small muted">{entryLabel(e)}</span><State e={e} /></span>
    <b><DayOf date={date} /></b>
  </a>
);

const AHEAD = 365; // days

// ComingUp draws the next titles to come, by month. What follows it (children)
// waits until they are filled in, so it isn't pushed down.
function ComingUp({ tools, children }) {
  const now = new Date();
  const { data, error } = useFetch(`/calendar?from=${iso(now)}&to=${iso(addDays(now, AHEAD))}`, 60000, { keep: true });
  const { data: dls, error: dlError } = useFetch(can('manage_downloads') ? '/downloads?status=downloading,queued' : null, 10000);
  const ready = usePatience() || ((data || error) && (dls || dlError || !can('manage_downloads')));
  const columns = useColumns(), wide = columns > 0;
  const { months, more } = comingUp(data?.entries || [], dls || [], columns, now);
  const room = columns - months.reduce((n, m) => n + m.cards.length, 0);
  const share = (n) => (wide ? { flex: `${n} ${n} ${(n - 1) * 16}px` } : null); // every card is equally wide
  return (
    <>
      <div class="page-head coming-head"><h1>{strings.home.comingUp}</h1><span>{wide && <a href="#/calendar">{strings.pages.calendar}</a>}{tools}</span></div>
      <Error error={error} />
      <div class={`coming ${months.length > 2 ? 'many' : ''}`}>
        {!ready ? <section class="grow"><h3 class="month">&nbsp;</h3><div class="coming-cards">{Array.from({ length: columns || 2 }, (_, i) => <i key={i} class="skel" />)}</div></section>
          : months.map(({ month, weeks, cards, rows }) => (
            <section key={month} style={share(cards.length)}>
              <h3 class="month">{dateOf(`${month}-01`).toLocaleDateString('en-GB', { month: 'long' })}{weeks > 0 && <span>{fill(strings.home.inWeeks, { n: weeks })}</span>}</h3>
              {cards.length > 0 && <div class="coming-cards">{cards.map((x, i) => <ComingCard key={x.e ? `e${x.e.mediaId}` : `d${x.d.id}`} x={x} half={!wide && !(cards.length % 2 && i === 0)} />)}</div>}
              {rows.map((x) => <ComingRow key={x.e.mediaId} x={x} />)}
            </section>
          ))}
        {ready && wide && months.length > 0 && room > 0 && <div style={share(room)} />}
        {ready && data && !months.length && <p class="muted small">{strings.home.nothing}</p>}
      </div>
      {ready && more > 0 && <a class="small coming-more" href="#/downloads">{fill(strings.home.moreInDownloads, { n: more })}</a>}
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
      <ComingUp tools={!going.data?.length && !(going.loading && can('watch')) && <PlayerButton />}>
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
      </ComingUp>
    </section>
  );
}
