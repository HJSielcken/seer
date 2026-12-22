// Downloads: when each one is ready, and everything you can do to it.
import { Fragment } from 'preact';
import { useState } from 'preact/hooks';
import { api, bytes, eta } from './api.js';
import { useFetch, useList, useParam, usePatience, useWide } from './hooks.js';
import { Drawer, Error, Filters, Progress, Skeleton, Spinner, Thumb } from './components.jsx';
import { allDownloads } from './commands.js';
import { ask, toast } from './dialog.jsx';
import { History, kindLabels as historyKinds } from './more.jsx';
import { Icon } from './icons.jsx';
import { Menu } from './menu.jsx';
import { clock, dlEpisodes, finish, finishAt, finishText, inTrouble, isLive, isPaused, isRunning, plural } from './format.js';

const speed = (b) => (b ? `${bytes(b)}/s` : '0 B/s');
const stateLabels = {
  downloading: 'Downloading', forcedDL: 'Forced', metaDL: 'Fetching metadata', forcedMetaDL: 'Fetching metadata',
  stalledDL: 'Stalled', queuedDL: 'Queued', pausedDL: 'Paused', stoppedDL: 'Paused', checkingDL: 'Checking',
  checkingResumeData: 'Checking', moving: 'Moving', uploading: 'Seeding', stalledUP: 'Seeding', pausedUP: 'Done',
  stoppedUP: 'Done', queuedUP: 'Done', forcedUP: 'Seeding', error: 'Error', missingFiles: 'Missing files',
};
const statusLabels = { queued: 'Queued', downloading: 'Downloading', completed: 'Downloaded', imported: 'Imported', failed: 'Failed', removed: 'Removed' };
const kindLabels = { video: 'video', sample: 'sample, skipped', subtitle: 'subtitle', blocked: 'blocked', other: 'not imported' };
const when = (t) => (t ? new Date(t).toLocaleString('en-GB') : undefined);

function TorrentDetails({ d }) {
  const live = isLive(d);
  const [showFiles, setShowFiles] = useState(false);
  const { data, error } = useFetch(live && showFiles ? `/downloads/${d.id}/files` : null, live && showFiles ? 3000 : 0);
  const t = d.live;
  const info = [
    ['Status in seer', statusLabels[d.status] || d.status],
    t && ['qBittorrent state', `${stateLabels[t.state] || t.state} (${t.state})`],
    ['Info hash', d.infoHash + (d.clientHash ? ` (qBittorrent id ${d.clientHash})` : '')],
    ['Indexer', d.indexer],
    ['Score', d.score],
    ['Save path', d.savePath || t?.save_path],
    ['Content path', d.contentPath || t?.content_path],
    t && ['Downloaded', `${bytes(t.downloaded) || '0 B'} of ${bytes(t.size)}`],
    t && ['Ratio', t.ratio?.toFixed(2)],
    t && ['Category', t.category],
    ['Added', when(d.addedAt)],
    ['Updated', when(d.updatedAt)],
    d.strikes ? ['Strikes', d.strikes] : null,
    d.error ? ['Last error', d.error] : null,
  ].filter((x) => x && x[1] !== undefined && x[1] !== '');
  return (
    <div class="torrent-details">
      <dl>{info.map(([k, v]) => <Fragment key={k}><dt>{k}</dt><dd>{String(v)}</dd></Fragment>)}</dl>
      {live && (
        <Drawer small title={`Files${data ? ` (${data.length})` : ''}`} open={showFiles} onToggle={() => setShowFiles(!showFiles)}>
          {!data && !error && <Spinner />}
          {error && <p class="muted small">Files unavailable: {error.message}</p>}
          {data && !data.length && <p class="muted small">No file list yet (fetching metadata).</p>}
          {data?.map((f) => (
            <div class={`tfile ${f.priority === 0 ? 'skipped' : ''}`} key={f.name}>
              <div class="wrap small">{f.name}</div>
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
        </Drawer>
      )}
    </div>
  );
}

// Track draws a download on the time axis: filled to its progress, ending
// where it finishes. Without an axis (span 0) it takes the whole width. The
// label stands beside a bar that is too short for it.
function Track({ d, span }) {
  const t = finish(d);
  const width = span && t && !isPaused(d) ? Math.max(0.5, Math.min(100, ((t - Date.now()) / span) * 100)) : 100;
  const short = width < 30;
  const pct = Math.floor(d.progress * 100);
  const label = finishText(d);
  const text = <><span class="pct">{pct}%</span><b>{label}</b></>;
  return (
    <div class={`track ${short ? 'short' : ''}`}>
      <div class={`bar ${t && !isPaused(d) ? '' : 'waiting'}`} style={{ width: `${width}%` }} role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={`${d.mediaTitle || d.title}, ${label}`}>
        <div class="fill" style={{ width: `${pct}%` }} />
        {!short && text}
      </div>
      {short && text}
    </div>
  );
}

export function DownloadList({ items, reload, compact, span = 0 }) {
  const [busy, setBusy] = useState(null);
  const [open, setOpen] = useState({});
  const act = async (d, action) => {
    setBusy(d.id);
    try { await api.post(`/downloads/${d.id}/${action}`); } catch (e) { toast(e.message, true); }
    setBusy(null);
    reload();
  };
  const del = async (d, query) => {
    try { await api.del(`/downloads/${d.id}?${query}`); } catch (e) { toast(e.message, true); }
    reload();
  };
  const remove = async (d) => {
    const v = await ask({
      title: 'Remove this download?', text: `${d.title} and its data are removed from qBittorrent.`,
      options: [{ label: 'Block it and find another', value: 'block', kind: 'primary' }, { label: 'Just remove', value: 'remove', kind: 'danger' }],
    });
    if (v) del(d, `blocklist=${v === 'block' ? 1 : 0}&deleteFiles=1`);
  };
  return (
    <div class="downloads">
      {items.map((d) => {
        const t = d.live;
        const active = d.status === 'downloading' || d.status === 'queued';
        const live = isLive(d);
        const trouble = inTrouble(d);
        const btn = (action, icon, label, title) => <button disabled={busy === d.id} title={title} onClick={() => act(d, action)}><Icon name={icon} size={16} />{label}</button>;
        return (
          <article class={`download ${compact ? 'compact' : ''} ${trouble ? 'trouble' : ''} ${live ? '' : 'past'}`} key={d.id}>
            {!compact && (
              <div class="download-head">
                <Thumb path={d.posterPath} />
                <div>
                  <a href={`#/media/${d.mediaId}`}><strong>{d.mediaTitle || 'Unknown title'}</strong></a>
                  {d.season != null && <div class="small">{dlEpisodes(d)}</div>}
                </div>
              </div>
            )}
            <div class="download-body">
              {live && <Track d={d} span={span} />}
              <div class="stats small muted">
                {compact && d.season != null && <span class="state">{dlEpisodes(d)}</span>}
                <span class="state">{live ? stateLabels[t?.state] || t?.state || statusLabels[d.status] : statusLabels[d.status] || d.status}</span>
                {active && finish(d) && <span>{eta(d.eta)} left</span>}
                {t && active && <span>↓ {speed(t.dlspeed)}</span>}
                {t && active && t.upspeed > 0 && <span>↑ {speed(t.upspeed)}</span>}
                <span>{bytes(d.size)}</span>
                {t && active && <span>{plural(t.num_seeds, 'seed')}, {plural(t.num_leechs, 'peer')}</span>}
                {t?.force_start && <span>forced</span>}
                {d.strikes ? <span class="bad">{plural(d.strikes, 'strike')}</span> : null}
                <span>{d.indexer}</span>
              </div>
              {d.error && <div class="download-error small bad"><Icon name="warn" size={16} /><span class="wrap">{d.error}</span></div>}
              <button class="release-toggle" title={d.title} aria-expanded={!!open[d.id]} onClick={() => setOpen({ ...open, [d.id]: !open[d.id] })}>
                <Icon name={open[d.id] ? 'open' : 'right'} size={14} /><span>{d.title}</span>
              </button>
              {open[d.id] && <TorrentDetails d={d} />}
              <div class="controls">
                {active && (isPaused(d) ? btn('resume', 'play', 'Resume') : btn('pause', 'pause', 'Pause'))}
                {d.status === 'completed' && btn('import', 'down', 'Import now')}
                {live
                  ? <button class="danger" disabled={busy === d.id} onClick={() => remove(d)}><Icon name="trash" size={16} />Remove</button>
                  : <button title="Remove this entry from the list" onClick={() => del(d, 'forget=1')}><Icon name="x" size={16} />Remove entry</button>}
                {live && (
                  <Menu small label={`More for ${d.mediaTitle || d.title}`} items={[
                    active && (t?.force_start ? { label: 'Stop forcing', icon: 'fast', run: () => act(d, 'unforce') }
                      : { label: 'Force start', icon: 'fast', hint: "Ignores qBittorrent's queue limits", run: () => act(d, 'force') }),
                    active && { label: 'Top of queue', icon: 'top', run: () => act(d, 'top') },
                    active && { label: 'Reannounce', icon: 'refresh', hint: 'Asks trackers for more peers', run: () => act(d, 'reannounce') },
                    { label: 'Recheck', icon: 'check', hint: 'Checks the data on disk', run: () => act(d, 'recheck') },
                  ]} />
                )}
              </div>
            </div>
          </article>
        );
      })}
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
  const { data: all, error, reload } = useFetch('/downloads', 3000);
  const { data: tr, error: trError } = useFetch('/transfer', 3000);
  // Everything appears together; qBittorrent's speeds may take longer.
  const waited = usePatience();
  const data = waited || tr || trError ? all : null;
  const [showDone, setShowDone] = useState(false);
  const active = (data || []).filter(isLive)
    .sort((a, b) => (finish(a) || Infinity) - (finish(b) || Infinity));
  const done = (data || []).filter((d) => !isLive(d));
  const times = active.filter((d) => !isPaused(d)).map(finish).filter(Boolean);
  // The axis ends just after the last download that finishes within a day.
  const narrow = useList(); // no room for the axis
  const near = times.filter((t) => t - Date.now() < 864e5);
  const span = near.length && !narrow ? Math.max(15 * 60000, (near.at(-1) - Date.now()) * 1.08) : 0;
  const wide = useWide();
  const [show, setShow] = useParam('show');
  // History starts closed. Open, its kind is in the address, so Back from a
  // title returns to it. Opening and closing is no step for Back.
  const [kind, setKind] = useParam('history');
  const [, toggleHistory] = useParam('history', '', { replace: true });
  const allKinds = 'all';
  const historyKind = kind === allKinds ? '' : kind;
  const pickKind = (k) => setKind(k || allKinds);
  const views = {
    '': () => true, running: isRunning, paused: isPaused, trouble: inTrouble,
  };
  const n = (k) => (views[k] ? active.filter(views[k]).length : 0);
  // A view that emptied itself goes back to all.
  const view = n(show) ? show : '';
  const list = active.filter(views[view]);
  return (
    <section class="with-side">
      <div class="page-head">
        <h1>{!data ? <>Activity<br />&nbsp;</> : times.length ? <>Next up<br />{finishAt(times[0])}</> : active.length ? <>Nothing<br />finishing yet</> : <>All<br />quiet</>}</h1>
        <a class="button" href="#/activity/blocked">Blocked releases</a>
      </div>
      <aside class="side-col" aria-label="Summary and filters">
        <div class="lead">
          {!tr && !trError && <>&nbsp;<br />&nbsp;<br />&nbsp;</>}
          {tr?.connection_status && (
            <>
              <strong>↓ {speed(tr.dl_info_speed)}</strong>{tr.dl_rate_limit ? ` (limit ${speed(tr.dl_rate_limit)})` : ''} across {plural(n('running'), 'download')}<br />
              <strong>↑ {speed(tr.up_info_speed)}</strong>{tr.up_rate_limit ? ` (limit ${speed(tr.up_rate_limit)})` : ''}, qBittorrent is {tr.connection_status}
              {near.length > 1 && <><br />The last one is ready <strong>{finishAt(times.at(-1))}</strong></>}
            </>
          )}
        </div>
        {active.some((d) => d.status !== 'completed') && (
          <div class="actions">
            {active.some((d) => d.status !== 'completed' && !isPaused(d))
              ? <button onClick={() => allDownloads('pause').then(reload, (e) => toast(e.message, true))}><Icon name="pause" size={16} />Pause all</button>
              : <button onClick={() => allDownloads('resume').then(reload, (e) => toast(e.message, true))}><Icon name="play" size={16} />Resume all</button>}
          </div>
        )}
        {active.length > 1 && (
          <Filters label="Downloads" value={view} onChange={setShow} options={[
            ['', 'All', n('')], ['running', 'Running', n('running')], ['paused', 'Paused', n('paused')], ['trouble', 'Needs attention', n('trouble')]]} />
        )}
        {wide && kind && <Filters label="History" value={historyKind} onChange={pickKind} options={[['', 'All'], ...Object.entries(historyKinds).map(([k, [l]]) => [k, l])]} />}
      </aside>
      <div class="main-col" key={data ? 'list' : 'wait'}>
      <Error error={error} />
      {!data && !error && <Skeleton kind="rows tall" n={5} />}
      <h2 class="sr">Downloading</h2>
      {data && !active.length && <p class="muted">Nothing is downloading.</p>}
      {span > 0 && <Axis span={span} />}
      <DownloadList items={list} reload={reload} span={span} />
      {done.length > 0 && (
        <Drawer title={`Finished, failed and removed downloads (${done.length})`} open={showDone} onToggle={() => setShowDone(!showDone)}>
          <DownloadList items={done.slice(0, 100)} reload={reload} />
        </Drawer>
      )}
      {(data || error) && (
        <Drawer title="History" open={!!kind} onToggle={() => toggleHistory(kind ? '' : allKinds)}>
          <History kind={historyKind} onKind={wide ? null : pickKind} />
        </Drawer>
      )}
      </div>
    </section>
  );
}
