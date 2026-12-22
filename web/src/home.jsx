// This week: what lands when, then what is popular to request.
import { useState } from 'preact/hooks';
import { api, can, img } from './api.js';
import { useFetch, useList, useParam, usePatience } from './hooks.js';
import { Badge, Error, HitCard, Seg, Skeleton, Thumb } from './components.jsx';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { RequestSeries } from './monitor.jsx';
import { addDays, dlEpisodes, epCode, finish, finishText, inTrouble, iso, isPaused, isRunning, plural } from './format.js';

export const entryLabel = (e) => e.kind === 'episode'
  ? (e.episodes > 1 ? `${epCode(e.season)} · ${e.episodes} episodes` : `${epCode(e.season, e.episode)}${e.episodeTitle ? ` · ${e.episodeTitle}` : ''}`)
  : e.kind === 'digital' ? 'Digital / Blu-ray release' : 'In cinemas';

function Slot({ href, poster, time, title, sub, live, held, state }) {
  return (
    <a class={`slot ${live ? 'live' : ''} ${held ? 'held' : ''}`} href={href}>
      {poster && <img src={img(poster)} alt="" loading="lazy" />}
      <span class="slot-text">
        {time && <b class="slot-time">{time}</b>}
        <strong>{title}</strong>
        <span class="small muted">{sub}</span>
        {state}
      </span>
    </a>
  );
}

// Week draws the seven days. What follows it (children) waits until they are
// filled in, so it isn't pushed down.
function Week({ children }) {
  const start = new Date();
  const days = Array.from({ length: 7 }, (_, i) => addDays(start, i));
  const first = iso(days[0]);
  const { data, error } = useFetch(`/calendar?from=${first}&to=${iso(days[6])}`, 60000, { keep: true });
  const { data: dls, error: dlError } = useFetch(can('manage_downloads') ? '/downloads?status=downloading,queued' : null, 10000);
  const entries = data?.entries || [];
  const running = (dls || []).map((d) => ({ d, t: finish(d) }));
  const on = (k) => running.filter(({ t }) => (t ? iso(t) === k : k === first)).sort((a, b) => (a.t || Infinity) - (b.t || Infinity));
  const busy = (dls || []).filter(isRunning).length;
  const still = running.length - busy;
  const ready = usePatience() || ((data || error) && (dls || dlError || !can('manage_downloads')));
  // In a list, today comes in full and each day after it keeps to a few lines.
  const list = useList();
  const later = entries.filter((e) => e.date > first).length;
  return (
    <>
      <div class="page-head">
        <h1>{start.toLocaleDateString('en-GB', { weekday: 'long' })}<br />{start.toLocaleDateString('en-GB', { day: 'numeric', month: 'long' })}</h1>
        <p class="lead" style={ready ? undefined : { visibility: 'hidden' }}>
          {can('manage_downloads') && <>{busy ? `${plural(busy, 'download')} running` : 'Nothing is downloading'}{still ? `, ${still} paused or stuck.` : '.'}<br /></>}
          {data ? (later ? `${plural(later, 'release')} later this week.` : 'Nothing else is planned this week.') : ''}<br />
          <a href="#/calendar">Four weeks in the calendar</a>
        </p>
      </div>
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
                <Slot key={'d' + x.id} live held={isPaused(x) || (inTrouble(x) && !finish(x))} href={`#/media/${x.mediaId}`} poster={j < 2 && x.posterPath} time={finishText(x).replace('Tomorrow ', '')}
                  title={x.mediaTitle || x.title} sub={[dlEpisodes(x), `${Math.floor(x.progress * 100)}%`].filter(Boolean).join(', ')} />
              ))}
              {live.length > 4 && <a class="small" href="#/activity">{live.length - 4} more in Activity</a>}
              {shown.map((e, j) => (
                <Slot key={j} href={`#/media/${e.mediaId}`} poster={e.posterPath} title={e.title} sub={entryLabel(e)}
                  state={e.hasFile ? <Badge status="available" /> : !e.monitored ? <span class="small muted">Not monitored</span> : null} />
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

function Ranked({ row, reload }) {
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState(null);
  const [series, setSeries] = useState(null); // choosing what to request of it
  const request = async (r) => {
    setBusy(r.tmdbId);
    try {
      await api.post('/requests', { type: r.type, tmdbId: r.tmdbId, seasons: [] });
      toast(can('auto_approve') ? `${r.title} requested. seer is searching for it.` : `${r.title} requested. It waits for approval.`);
      await reload();
    } catch (e) { toast(e.message, true); }
    setBusy(null);
  };
  return (
    <>
      <ol class="ranked">
        {row.results.slice(0, all ? undefined : 10).map((r, i) => (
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
      {row.results.length > 10 && <button class="plain" onClick={() => setAll(!all)}>{all ? 'Show the first 10' : `Show all ${row.results.length}`}</button>}
    </>
  );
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
  const { data, error, reload } = useFetch(`/discover/home?type=${type}`, 300000, { keep: true });
  return (
    <section class="full">
      <Week>
        <div class="section-head">
          <h2>Popular to request</h2>
          <Seg label="Type" value={type} onChange={pick} options={[['movie', 'Movies'], ['tv', 'Series']]} />
        </div>
        <Error error={error} />
        {!data && !error && <><h3>&nbsp;</h3><Skeleton kind="ranked" n={10} /></>}
        {data?.map((row, i) => (
          <div class="row-section" key={row.key}>
            <h3>{row.title}</h3>
            {i === 0 ? <Ranked row={row} reload={reload} /> : <div class="scroller">{row.results.map((r) => <HitCard key={r.type + r.tmdbId} r={r} />)}</div>}
          </div>
        ))}
      </Week>
    </section>
  );
}
