// Downloads: when each one is ready, and everything you can do to it.
import { Fragment } from 'preact';
import { useState } from 'preact/hooks';
import { api, bytes, can, eta } from './api.js';
import { useFetch, useList, useParam, usePatience, useWide } from './hooks.js';
import { Drawer, Error, Facts, Filters, Progress, Skeleton, Spinner, Thumb } from './components.jsx';
import { Attention } from './attention.jsx';
import { useCancel } from './cancel.jsx';
import { toast } from './dialog.jsx';
import { act, pauseMany, useDoing } from './downloading.js';
import { History, historyFilters } from './history.jsx';
import { Icon } from './icons.jsx';
import { Menu } from './menu.jsx';
import { MoveDownload } from './move.jsx';
import { fill, strings } from './strings.js';
import { clock, dateTime, dlEpisodes, epNumbers, finish, finishAt, finishLabel, finishText, inTrouble, isPack, isPaused, isRunning, plural, seasonName } from './format.js';

const w = strings.downloads;
const speed = (b) => (b ? `${bytes(b)}/s` : '0 B/s');
const stateLabels = {
  downloading: 'Downloading', forcedDL: 'Forced', metaDL: 'Fetching metadata', forcedMetaDL: 'Fetching metadata',
  stalledDL: 'Stalled', queuedDL: 'Queued', pausedDL: 'Paused', stoppedDL: 'Paused', checkingDL: 'Checking',
  checkingResumeData: 'Checking', moving: 'Moving', uploading: 'Seeding', stalledUP: 'Seeding', pausedUP: 'Done',
  stoppedUP: 'Done', queuedUP: 'Done', forcedUP: 'Seeding', error: 'Error', missingFiles: 'Missing files',
};
const statusLabels = { queued: 'Queued', downloading: 'Downloading', completed: 'Downloaded' };

const byName = (a, b) => a.localeCompare(b, 'en', { numeric: true });

// sortFiles puts what goes in the library in main (with what is blocked) and
// the rest, like featurettes and subtitles, in more. Names lose the folder
// that everything is in.
function sortFiles(d, files) {
  const top = files[0]?.name.split('/')[0] + '/';
  const cut = files.every((f) => f.name.startsWith(top)) ? top.length : 0;
  const all = files.map((f) => ({ ...f, name: f.name.slice(cut), path: f.name }));
  const videos = all.filter((f) => f.kind === 'video').sort((a, b) => b.size - a.size);
  const episodes = videos.filter((f) => f.episodes?.length).sort((a, b) => a.episodes[0] - b.episodes[0]);
  const wanted = d.mediaType === 'movie' ? videos.slice(0, 1) : episodes.length ? episodes : videos;
  const main = [...all.filter((f) => f.kind === 'blocked'), ...wanted];
  // The rest goes by folder and name, the loose files last.
  const more = new Map();
  all.filter((f) => !main.includes(f)).forEach((f) => {
    const dir = f.name.slice(0, Math.max(0, f.name.lastIndexOf('/')));
    more.set(dir, [...(more.get(dir) || []), f]);
  });
  more.forEach((list) => list.sort((a, b) => byName(a.name, b.name)));
  return { main, more: [...more].sort(([a], [b]) => !a - !b || byName(a, b)) };
}

function TorrentFile({ f }) {
  const skipped = f.priority === 0;
  const scarce = f.availability >= 0 && f.availability < 1 && f.progress < 1;
  const kind = f.kind === 'sample' ? (skipped ? w.sampleSkipped : w.sample) : f.kind === 'blocked' ? w.blockedFile : '';
  return (
    <div class={`tfile ${skipped ? 'skipped' : ''}`}>
      <div class="tfile-line small">
        <span class="wrap">{f.name.split('/').at(-1).match(/[^._]*[._]?/g).map((part) => <>{part}<wbr /></>)}</span>
        <span class="muted">{bytes(f.size) || '0 B'}</span>
        <span class="tfile-pct">{skipped ? '' : f.progress >= 1 ? <><Icon name="check" size={16} /><span class="sr">{w.downloaded}</span></> : `${Math.floor(f.progress * 100)}%`}</span>
      </div>
      {(kind || skipped || scarce) && (
        <div class="muted small stats">
          {kind && <span class={`kind ${f.kind}`}>{kind}</span>}
          {skipped ? f.kind !== 'sample' && <span>{w.notDownloading}</span> : scarce && <span>{fill(w.available, { pct: Math.floor(f.availability * 100) })}</span>}
        </div>
      )}
      {!skipped && f.progress < 1 && <Progress value={f.progress} />}
    </div>
  );
}

// TorrentFiles leaves the episodes out (rest) where they stand below already.
function TorrentFiles({ d, rest }) {
  const { data, error } = useFetch(`/downloads/${d.id}/files`, 3000);
  const [showMore, setShowMore] = useState(false);
  if (!data) return error ? <p class="muted small">Files unavailable: {error.message}</p> : <Spinner />;
  if (!data.length) return <p class="muted small">Waiting for the file list.</p>;
  const { main, more } = sortFiles(d, data);
  const others = more.flatMap(([, files]) => files);
  const shown = rest ? main.filter((f) => !f.episodes?.length) : main;
  return (
    <>
      {shown.map((f) => <TorrentFile key={f.path} f={f} />)}
      {others.length > 0 && (
        <Drawer small title={`${plural(others.length, main.length ? 'other file' : 'file')}, ${bytes(others.reduce((n, f) => n + f.size, 0)) || '0 B'}`} open={showMore} onToggle={() => setShowMore(!showMore)}>
          {more.map(([dir, files]) => (
            <Fragment key={dir}>
              {dir && <div class="tfile-dir small muted">{dir}</div>}
              {files.map((f) => <TorrentFile key={f.path} f={f} />)}
            </Fragment>
          ))}
        </Drawer>
      )}
    </>
  );
}

// TorrentDetails opens under a release: its files, then what is only of use
// when something is wrong.
function TorrentDetails({ d, rest }) {
  const [open, setOpen] = useState(false);
  const t = d.live;
  const info = [
    ['Indexer', d.indexer],
    ['Score', d.score],
    t && ['Seeders and peers', `${t.num_seeds} and ${t.num_leechs}`],
    t && ['Ratio', t.ratio?.toFixed(2)],
    t && ['Downloaded', `${bytes(t.downloaded) || '0 B'} of ${bytes(t.size)}`],
    t && ['Upload', speed(t.upspeed)],
    ['Added', dateTime(d.addedAt)],
    ['Updated', dateTime(d.updatedAt)],
    t && ['Category', t.category],
    t && ['qBittorrent state', t.state],
    ['Save path', d.savePath || t?.save_path, true],
    ['Content path', d.contentPath || t?.content_path, true],
    ['Info hash', d.infoHash + (d.clientHash ? ` (qBittorrent id ${d.clientHash})` : ''), true],
  ];
  return (
    <div class="torrent-details">
      <TorrentFiles d={d} rest={rest} />
      <Drawer small title="Technical details" open={open} onToggle={() => setOpen(!open)}><Facts rows={info} /></Drawer>
    </div>
  );
}

// Track draws progress on the time axis: filled to pct, ending where it
// finishes. Without an axis (span 0) or an end it takes the whole width. The
// label stands beside a bar that is too short for it. text is what it says at the left.
export function Track({ pct, end, label, name, span, low, text: said = `${pct}%` }) {
  const width = span && end ? Math.max(0.5, Math.min(100, ((end - Date.now()) / span) * 100)) : 100;
  const short = width < 30;
  const text = <><span class="pct">{said}</span><b>{label}</b></>;
  return (
    <div class={`track ${short ? 'short' : ''} ${low ? 'low' : ''}`}>
      <div class={`bar ${end ? '' : 'waiting'}`} style={{ width: `${width}%` }} role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={`${name}, ${label}`}>
        <div class="fill" style={{ width: `${pct}%` }} />
        {!short && text}
      </div>
      {short && text}
    </div>
  );
}
export const trackOf = (d) => ({ pct: Math.floor(d.progress * 100), end: isPaused(d) ? null : finish(d), label: finishText(d), name: `${d.mediaTitle || d.title}${dlEpisodes(d) ? ` ${dlEpisodes(d)}` : ''}` });

// Busy stands in place of a button while what it does is being done.
const Busy = ({ words }) => <button class="busy" disabled><i class="spinner" /><span role="status">{words}</span></button>;

// Download is one download. In a group, inGroup leaves out what its row says.
function Download({ d, reload, cancel, compact, inGroup, span = 0 }) {
  const [open, setOpen] = useState(false);
  const [moving, setMoving] = useState(false);
  const doing = useDoing()(d);
  const run = (action, words, done) => act([d.id], words, reload, async () => {
    await api.post(`/downloads/${d.id}/${action}`);
    if (done) toast(done);
  });
  const t = d.live;
  const active = d.status === 'downloading' || d.status === 'queued';
  // The bar says it all while it just downloads; the line names other states.
  const plain = active && t?.state === 'downloading' && !inTrouble(d);
  const btn = (action, icon, label, words) => <button onClick={() => run(action, words)}><Icon name={icon} size={16} />{label}</button>;
  return (
    <article class={`download ${compact || inGroup ? 'compact' : ''} ${inTrouble(d) && !inGroup ? 'trouble' : ''}`}>
      {!compact && !inGroup && (
        <div class="download-head">
          <Thumb path={d.posterPath} />
          <div>
            <a href={`#/media/${d.mediaId}`}><strong>{d.mediaTitle || 'Unknown title'}</strong></a>
            {d.season != null && <div class="small">{dlEpisodes(d)}</div>}
          </div>
        </div>
      )}
      <div class="download-body">
        {!inGroup && <Track {...trackOf(d)} span={span} />}
        <div class="stats small muted">
          {compact && d.season != null && <span class="state">{dlEpisodes(d)}</span>}
          {(!plain || !finish(d)) && <span class="state">{stateLabels[t?.state] || t?.state || statusLabels[d.status]}</span>}
          {active && !isPaused(d) && finish(d) && <span>{eta(d.eta)} left</span>}
          {active && t?.dlspeed > 0 && <span>↓ {speed(t.dlspeed)}</span>}
          <span>{bytes(d.size)}</span>
          {active && t && <span>{plural(t.num_seeds, 'seeder')}</span>}
        </div>
        {d.error && <div class="download-error small bad"><Icon name="warn" size={16} /><span class="wrap">{d.error}</span></div>}
        <button class="release-toggle" title={d.title} aria-expanded={open} onClick={() => setOpen(!open)}>
          <Icon name={open ? 'open' : 'right'} size={14} /><span>{d.title}</span>
        </button>
        {open && <TorrentDetails d={d} rest={inGroup && isPack(d)} />}
        <div class="controls">
          {doing ? <Busy words={doing} />
            : d.status === 'completed' ? btn('import', 'down', w.importNow, w.importing)
              : active && (isPaused(d) ? btn('resume', 'play', w.resume, w.resuming) : btn('pause', 'pause', w.pause, w.pausing))}
          {!inGroup && <button class="danger" onClick={() => cancel(one(d))}><Icon name="x" size={16} />Cancel</button>}
          <Menu small disabled={!!doing} label={`More for ${d.mediaTitle || d.title}`} items={[
            can('manage_library') && { label: 'Move to another title', icon: 'out', run: () => setMoving(true) },
            active && (t?.force_start ? { label: 'Stop forcing', icon: 'fast', run: () => run('unforce', w.unforcing) }
              : { label: 'Force start', icon: 'fast', hint: 'Skips the queue', run: () => run('force', w.forcing) }),
            active && { label: 'Top of queue', icon: 'top', run: () => run('top', w.topping, w.topped) },
            active && { label: 'Find more peers', icon: 'refresh', run: () => run('reannounce', w.findingPeers, w.askedPeers) },
            { label: 'Check downloaded data', icon: 'check', run: () => run('recheck', w.startingCheck, w.checkStarted) },
          ]} />
        </div>
        {moving && <MoveDownload d={d} onClose={() => setMoving(false)} onDone={() => { setMoving(false); reload(); }} />}
      </div>
    </article>
  );
}

const counted = (items) => (items.length === 1 && isPack(items[0]) ? '1 season pack' : plural(items.length, 'download'));
const epName = (d) => (d.episodes?.length === 1 ? `episode ${epNumbers(d)}` : `episodes ${epNumbers(d)}`);
// one is what to ask when one download is cancelled.
const one = (d) => (d.season == null ? { items: [d], title: `Cancel ${d.mediaTitle || 'this download'}?` }
  : { items: [d], title: `Cancel ${isPack(d) ? seasonName(d.season).toLowerCase() : epName(d)}?`, about: `${d.mediaTitle}${isPack(d) ? ', 1 season pack' : `, ${seasonName(d.season).toLowerCase()}`}` });

// groups puts the downloads of a series together, at the place of the first.
// A movie, or a series with only one download, stays by itself, but a running
// season pack opens to its episodes like the rest.
function groups(items) {
  const byTitle = new Map();
  items.forEach((d) => {
    const key = d.mediaType === 'tv' && d.season != null ? `m${d.mediaId}` : `d${d.id}`;
    byTitle.set(key, [...(byTitle.get(key) || []), d]);
  });
  return [...byTitle.values()];
}

const phase = (d) => {
  if (d.status === 'completed') return 'importing';
  if (isPaused(d)) return 'paused';
  if (inTrouble(d)) return d.live?.state === 'stalledDL' ? 'stalled' : 'in trouble';
  return finish(d) || /^(downloading|forcedDL)$/.test(d.live?.state || '') ? 'downloading' : 'waiting';
};
const phases = ['downloading', 'importing', 'waiting', 'paused', 'stalled', 'in trouble'];
const Phase = ({ of, n }) => <span class={['stalled', 'in trouble'].includes(of) ? 'bad' : ''}>{n} {of}</span>;
// Phases counts them: "2 downloading, 3 waiting, 1 stalled".
function Phases({ items }) {
  return phases.map((p) => [p, items.filter((d) => phase(d) === p).length]).filter(([, n]) => n).map(([p, n], i) => (
    <Fragment key={p}>{i > 0 && ', '}<Phase of={p} n={n} /></Fragment>
  ));
}

// PackEpisodes is how far each episode of a season pack is. They are files of
// one download, so there is nothing to do to one alone.
function PackEpisodes({ d }) {
  const { data, error } = useFetch(`/downloads/${d.id}/files`, 3000);
  const files = (data || []).filter((f) => f.episodes?.length).sort((a, b) => a.episodes[0] - b.episodes[0]);
  if (!files.length) {
    return <p class="muted small">{error ? `Episodes unavailable: ${error.message}` : !data ? 'Loading the episodes.' : data.length ? "The file names don't say which episode is which." : 'Waiting for the file list.'}</p>;
  }
  const found = new Set(files.flatMap((f) => f.episodes));
  const without = (d.episodes || []).filter((e) => !found.has(e));
  return (
    <>
      {files.map((f) => {
        const label = f.ready ? strings.status.available : f.progress >= 1 ? w.stateDownloaded : f.priority === 0 ? w.skipped : isPaused(d) ? w.paused : f.progress > 0 ? w.stateDownloading : strings.home.waiting;
        return (
          <div class="group-row pack-row" key={f.name} title={f.name}>
            <span class="ep-num">{epNumbers(f)}</span>
            <Track low pct={Math.floor(f.progress * 100)} end={f.ready || label === w.stateDownloaded || label === w.stateDownloading} label={label} name={`${d.season ? '' : 'Special, '}${epName(f)}`} span={0} />
          </div>
        );
      })}
      {without.length > 0 && <p class="muted small">No file found for {epName({ episodes: without })}.</p>}
    </>
  );
}

// Row is a download in an open season. Tapped, it shows the rest.
function Row({ d, reload, cancel }) {
  const [open, setOpen] = useState(false);
  return (
    <div class="group-row">
      <div class="group-line">
        <button class="group-open" aria-expanded={open} aria-label={`${d.season ? '' : 'Special, '}${epName(d)}, ${phase(d)}, details`} onClick={() => setOpen(!open)}>
          <span class="ep-num">{epNumbers(d)}</span>
          <Track low {...trackOf(d)} span={0} />
        </button>
        <button class="icon plain danger" title="Cancel" aria-label={`Cancel ${epName(d)}`} onClick={() => cancel(one(d))}><Icon name="x" /></button>
      </div>
      {open && <Download d={d} reload={reload} inGroup />}
      {open && isPack(d) && <PackEpisodes d={d} />}
    </div>
  );
}

function Season({ sn, items, only, reload, cancel }) {
  const [open, setOpen] = useState(false);
  const pack = items.length === 1 && isPack(items[0]) ? items[0] : null;
  const name = seasonName(sn);
  const sorted = [...items].sort((a, b) => (a.episodes?.[0] || 0) - (b.episodes?.[0] || 0) || b.id - a.id);
  const end = pack && !isPaused(pack) && finish(pack);
  return (
    <div class="group-season">
      <div class="group-line">
        <button class="group-open" aria-expanded={open} onClick={() => setOpen(!open)}>
          <Icon name={open ? 'open' : 'right'} size={16} />
          <span><strong>{name}</strong>
            <span class="small muted">{pack ? <>Season pack{pack.episodes?.length ? `: ${plural(pack.episodes.length, 'episode')} in one download` : ''}, {end ? `ready ${finishAt(end)}` : <Phase of={phase(pack)} />}</> : <Phases items={items} />}</span>
          </span>
        </button>
        {!only && (
          <button class="plain small danger" aria-label={`Cancel ${name.toLowerCase()}`} onClick={() => cancel({ items, title: `Cancel ${name.toLowerCase()}?`, about: `${items[0].mediaTitle}, ${counted(items)}` })}><Icon name="x" size={16} />Cancel</button>
        )}
      </div>
      {!open && pack?.error && <div class="download-error small bad"><Icon name="warn" size={16} /><span class="wrap">{pack.error}</span></div>}
      {open && (
        <div class="group-rows">
          {pack
            ? <><Download d={pack} reload={reload} inGroup /><PackEpisodes d={pack} /></>
            : sorted.map((d) => <Row key={d.id} d={d} reload={reload} cancel={cancel} />)}
        </div>
      )}
    </div>
  );
}

// Series is every download of one series, with what you do to all of them in
// its head and a season to open for the episodes.
function Series({ items, reload, cancel, span }) {
  const { mediaId, mediaTitle, posterPath } = items[0];
  const seasons = [...new Set(items.map((d) => d.season))].sort((a, b) => b - a);
  const names = [...seasons].reverse();
  const numbered = names.filter(Boolean);
  const seasonText = [numbered.length > 1 ? `Seasons ${numbered.length === 2 ? numbered.join(' and ') : numbered.at(-1) - numbered[0] === numbered.length - 1 ? `${numbered[0]} to ${numbered.at(-1)}` : numbered.join(', ')}` : numbered.length ? `Season ${numbered[0]}` : '', names.includes(0) ? 'specials' : ''].filter(Boolean).join(' and ');
  const size = items.reduce((n, d) => n + d.size, 0);
  const active = items.filter((d) => d.status !== 'completed');
  const running = active.filter((d) => !isPaused(d));
  const ends = running.map(finish).filter(Boolean).sort((a, b) => a - b);
  // Next to the time axis a bar ends where the last one finishes.
  const label = !ends.length ? (running.length || !active.length ? finishText(running[0] || items[0]) : 'Paused') : span ? finishLabel(ends.at(-1)) : `${ends.length > 1 || active.length > 1 ? 'Next ' : ''}${finishLabel(ends[0])}`;
  const pct = Math.floor((size ? items.reduce((n, d) => n + d.progress * d.size, 0) / size : items.reduce((n, d) => n + d.progress, 0) / items.length) * 100);
  const todo = running.length ? running : active;
  const doing = useDoing()(...todo);
  return (
    <article class="download group">
      <div class="download-head">
        <Thumb path={posterPath} />
        <div class="grow">
          <a href={`#/media/${mediaId}`}><strong>{mediaTitle}</strong></a>
          <div class="small muted">{seasonText}{items.length > 1 ? `, ${plural(items.length, 'download')}` : ''}{size ? `, ${bytes(size)}` : ''}</div>
        </div>
        <div class="group-actions">
          {active.length > 0 && (
            <button class={`icon plain ${doing ? 'busy' : ''}`} disabled={!!doing} title={doing || (running.length ? w.pauseAll : w.resumeAll)} aria-label={doing || `${running.length ? 'Pause' : 'Resume'} all of ${mediaTitle}`} onClick={() => pauseMany(todo, !running.length, reload)}>{doing ? <i class="spinner" /> : <Icon name={running.length ? 'pause' : 'play'} />}</button>
          )}
          <button class="icon plain danger" title="Cancel all" aria-label={`Cancel all of ${mediaTitle}`} onClick={() => cancel(items.length === 1 ? one(items[0]) : { items, title: `Cancel all of ${mediaTitle}?`, about: `${seasonText}, ${plural(items.length, 'download')}` })}><Icon name="x" /></button>
        </div>
      </div>
      <div class="download-body">
        <Track pct={pct} end={ends.at(-1)} label={label} name={mediaTitle} span={span} />
        {seasons.map((sn) => <Season key={sn} sn={sn} items={items.filter((d) => d.season === sn)} only={seasons.length === 1} reload={reload} cancel={cancel} />)}
      </div>
    </article>
  );
}

// DownloadList groups by series, except on the page of one title (compact).
export function DownloadList({ items, reload, compact, span = 0 }) {
  const [cancel, dialog] = useCancel(reload);
  return (
    <div class="downloads">
      {(compact ? items.map((d) => [d]) : groups(items)).map((g) => (g.length > 1 || (!compact && isPack(g[0]))
        ? <Series key={`m${g[0].mediaId}`} items={g} reload={reload} cancel={cancel} span={span} />
        : <Download key={g[0].id} d={g[0]} reload={reload} cancel={cancel} compact={compact} span={span} />))}
      {dialog}
    </div>
  );
}

function Axis({ span }) {
  const now = Date.now();
  const step = [5, 10, 15, 30, 60, 120, 240, 360, 720, 1440].find((m) => span / (m * 60000) <= 5) || 2880;
  const ticks = [];
  const first = new Date(now);
  first.setMinutes(Math.ceil((first.getMinutes() + 1) / Math.min(step, 60)) * Math.min(step, 60), 0, 0);
  for (let t = first.getTime(); t < now + span; t += step * 60000) ticks.push(t);
  return (
    <div class="axis" aria-hidden="true">
      <div><span class="now">{clock(new Date(now))}</span>
        {ticks.filter((t) => (t - now) / span > 0.11 && (t - now) / span < 0.96).map((t) => <span key={t} style={{ left: `${((t - now) / span) * 100}%` }}>{clock(new Date(t))}</span>)}</div>
    </div>
  );
}

export function Activity() {
  const { data: all, error, reload } = useFetch('/downloads?status=queued,downloading,completed', 3000);
  const { data: tr, error: trError } = useFetch('/transfer', 3000);
  // Everything appears together; qBittorrent's speeds may take longer.
  const waited = usePatience();
  const data = waited || tr || trError ? all : null;
  const active = [...(data || [])].sort((a, b) => (finish(a) || Infinity) - (finish(b) || Infinity));
  const times = active.filter((d) => !isPaused(d)).map(finish).filter(Boolean);
  // The axis ends just after the last download that finishes within a day.
  const narrow = useList(); // no room for the axis
  const near = times.filter((t) => t - Date.now() < 864e5);
  const span = near.length && !narrow ? Math.max(15 * 60000, (near.at(-1) - Date.now()) * 1.08) : 0;
  const wide = useWide();
  const [show, setShow] = useParam('show');
  // History starts closed. Open, it is in the address with its filter, so Back
  // from a title returns to it. Opening it is no step for Back.
  const [kind, setKind] = useParam('history');
  const [, redraw] = useState(0);
  const toggleHistory = () => {
    const [path, query] = location.hash.split('?');
    const params = new URLSearchParams(query);
    if (kind) params.delete('history');
    else params.set('history', 'all');
    history.replaceState(history.state, '', `${path}${params.toString() && `?${params}`}`);
    redraw((n) => n + 1);
  };
  const setHistoryKind = (k) => setKind(k || 'all');
  const historyKind = historyFilters.some(([k]) => k === kind) ? kind : '';
  const views = {
    '': () => true, running: isRunning, paused: isPaused, trouble: inTrouble,
  };
  const n = (k) => (views[k] ? active.filter(views[k]).length : 0);
  // A view that emptied itself goes back to all.
  const view = n(show) ? show : '';
  const list = active.filter(views[view]);
  const unfinished = active.filter((d) => d.status !== 'completed');
  const running = unfinished.filter((d) => !isPaused(d));
  const todo = running.length ? running : unfinished;
  const doing = useDoing()(...todo);
  return (
    <section class="with-side">
      <div class="page-head">
        <h1>Downloads</h1>
        {data && !active.length && <p class="lead">Nothing is downloading.</p>}
        <a class="button" href="#/downloads/blocked">Blocked downloads</a>
      </div>
      <aside class="side-col" aria-label="Summary and filters">
        <div class="lead">
          {!tr && !trError && <>&nbsp;<br />&nbsp;<br />&nbsp;</>}
          {tr?.connection_status && (
            <>
              <strong>↓ {speed(tr.dl_info_speed)}</strong>{tr.dl_rate_limit ? ` (limit ${speed(tr.dl_rate_limit)})` : ''} across {plural(n('running'), 'download')}<br />
              <strong>↑ {speed(tr.up_info_speed)}</strong>{tr.up_rate_limit ? ` (limit ${speed(tr.up_rate_limit)})` : ''}
              {tr.connection_status === 'disconnected' && <><br /><span class="bad">qBittorrent has no connection.</span></>}
              {near.length > 1 && <><br />The last one is ready <strong>{finishAt(times.at(-1))}</strong></>}
            </>
          )}
        </div>
        {todo.length > 0 && (
          <div class="actions">
            {doing ? <Busy words={doing} />
              : <button onClick={() => pauseMany(todo, !running.length, reload)}><Icon name={running.length ? 'pause' : 'play'} size={16} />{running.length ? w.pauseAll : w.resumeAll}</button>}
          </div>
        )}
        {active.length > 1 && (
          <Filters label="Downloads" value={view} onChange={setShow} options={[
            ['', 'All', n('')], ['running', 'Running', n('running')], ['paused', 'Paused', n('paused')], ['trouble', 'Stuck', n('trouble')]]} />
        )}
        {wide && kind && <Filters label="History" value={historyKind} onChange={setHistoryKind} options={historyFilters} />}
      </aside>
      <div class="main-col" key={data ? 'list' : 'wait'}>
      <Error error={error} />
      {!data && !error && <Skeleton kind="rows tall" n={5} />}
      {data && <Attention />}
      <h2 class="sr">Downloading</h2>
      {span > 0 && <Axis span={span} />}
      <DownloadList items={list} reload={reload} span={span} />
      {(data || error) && (
        <Drawer title="History" open={!!kind} onToggle={toggleHistory}>
          <History filter={historyKind} onFilter={wide ? null : setHistoryKind} />
        </Drawer>
      )}
      </div>
    </section>
  );
}
