// Stream: watching a torrent while it comes in, without a download (internal/stream). You
// choose one here, and from then on it plays as anything else, on any device. The same as
// ui/Streams.kt in the app.
import { useEffect, useRef, useState } from 'preact/hooks';
import { api, bytes, can, session } from './api.js';
import { isScreen } from './device.js';
import { Modal, toast } from './dialog.jsx';
import { Error as Failed, SearchStatus, Seg, SectionToggle, Spinner } from './components.jsx';
import { day, epCode, playTime, plural, qualityName, releaseKind } from './format.js';
import { useFetch, useSearch } from './hooks.js';
import { Icon } from './icons.jsx';
import { fromChrome, openPlayers, playStream, usePlayer } from './play-on.jsx';
import { thisDevice } from './player.jsx';
import { useTVs } from './playing.js';
import { Sites, WentWrong } from './releases.jsx';
import { isStreamable, mayFail, playsHow, readyFor } from './streaming.js';
import { fill, strings } from './strings.js';
import { onTV, tvPlayer } from './webos.js';

const w = strings.stream;
const wait = (ms) => new Promise((r) => { setTimeout(r, ms); });

// canStream tells whether somebody may, and the server does.
export const canStream = () => !!session.streams && can('stream') && (can('watch') || can('cast'));

// ---------------------------------------------------------------- one that starts

// untilReady asks how a stream is doing until it can play, and tells(status) meanwhile. It
// gives false once goes() does.
export async function untilReady(id, tells, goes) {
  for (let since = Date.now(); goes();) {
    try {
      const now = await api.quiet('GET', `/streams/${id}`);
      since = Date.now();
      if (!goes()) return false;
      if (now.state === 'failed') throw new Error(now.error);
      tells(now);
      if (now.state === 'ready') return true;
    } catch (e) {
      // The network can be away for a moment.
      if (!(e instanceof TypeError) || Date.now() - since > 30000) throw e;
    }
    await wait(1000);
  }
  return false;
}

export const drop = (id) => api.quiet('DELETE', `/streams/${id}`).catch(() => {});

export const peersOf = (s) => plural(s.peers, strings.count.peer, strings.count.peers);

// StreamStarts is what you see until there is enough of it.
export function StreamStarts({ status, onOther }) {
  return (
    <div class="stream-starts" role="status">
      <Spinner />
      <strong>{w.starting}</strong>
      <span class="small">{status?.peers > 0 ? fill(w.speed, { peers: peersOf(status), speed: bytes(status.speed) || '0 KB' }) : w.finding}</span>
      {status?.late && <span class="small">{w.late}</span>}
      <button type="button" onClick={onOther}>{w.another}</button>
    </div>
  );
}

// TorrentLine is in the options of the player: how the torrent does, and another one.
export function TorrentLine({ id, onOther }) {
  const [s, setS] = useState(null);
  useEffect(() => {
    let over = false;
    (async () => {
      while (!over) {
        const now = await api.quiet('GET', `/streams/${id}`).catch(() => null);
        if (!over && now) setS(now);
        await wait(2000);
      }
    })();
    return () => { over = true; };
  }, [id]);
  const time = s && playTime(readyFor(s));
  const ready = s && [fill(w.speed, { peers: peersOf(s), speed: bytes(s.speed) || '0 KB' }), time && fill(w.ready, { time })].filter(Boolean).join(' · ');
  return (
    <div class="torrent-line">
      <span class="grow"><span class="wrap">{s?.release}</span><span class="muted small block">{ready}</span></span>
      {onOther && <button type="button" onClick={() => onOther(s)}>{w.change}</button>}
    </div>
  );
}

// useTorrent is that line for what plays on another device, or in the player of an LG TV, with
// the dialog it opens. on is the device in the list of devices, or nothing for the TV this is.
// The old torrent plays until the new one can, and then change(id) has it go on with that.
export function useTorrent({ p, on, change, onOpen, onClose }) {
  const [title, setTitle] = useState(null);
  if (!p?.stream) return {};
  const mayChange = session.streams && can('stream');
  const close = () => { setTitle(null); onClose?.(); };
  return {
    line: <TorrentLine id={p.stream} onOther={mayChange && ((s) => { if (s) { setTitle(s.title); onOpen?.(); } })} />,
    dialog: title && <StreamPicker {...title} instead={{ on, stream: p.stream, change }} onClose={close} />,
  };
}

// ---------------------------------------------------------------- another one

let asked = null; // what the page of the title should ask a torrent for
let came = false; // the page behind the player is that of the title

// anotherTorrent leaves the player for the choice of a torrent, to go on at a time.
// here tells that the player opened from that page.
export function anotherTorrent(title, at, here) {
  if (title) asked = { ...title, at };
  if (title && !(came && here)) location.replace(`#/tmdb/${title.type}/${title.tmdbId}`);
  else history.back();
}

// takeAsked gives the page of a title what it should ask, once.
export function takeAsked(type, tmdbId) {
  const x = asked;
  if (!x || x.type !== type || x.tmdbId !== tmdbId) return null;
  asked = null;
  return { season: x.season, episode: x.episode, at: x.at };
}

// ---------------------------------------------------------------- choosing one

const sorters = {
  best: () => 0, // the server puts the best first
  seeders: (a, b) => b.seeders - a.seeders,
  smallest: (a, b) => part(a) - part(b),
};
const part = (r) => r.fileSize || r.size;
const quality = (r) => qualityName(r.info);
const kind = (r) => releaseKind(r.info) || strings.releases.unknownKind;
const size = (r) => [r.pack ? (r.fileSize ? fill(w.ofPack, { size: bytes(r.fileSize), all: bytes(r.size) }) : fill(w.aPack, { all: bytes(r.size) })) : bytes(r.size),
  plural(r.seeders, 'seeder')].filter(Boolean).join(' · ');

// Fit tells whether it plays, and what may go wrong.
const Fit = ({ r }) => {
  const bad = mayFail(r);
  return <span class={`fit small ${bad ? 'may-fail' : ''}`}><Icon name={bad ? 'warn' : 'check'} size={16} /><span>{playsHow(r)}</span></span>;
};

function Row({ r, open, onToggle, go }) {
  return (
    <div class={`offer ${r.unfit ? 'unfit' : ''}`}>
      <button class="offer-head" aria-expanded={open} onClick={onToggle}>
        <b>{quality(r) || '?'}</b>
        <span class="grow"><strong>{kind(r)}</strong><span class="muted small block">{size(r)}</span>{(mayFail(r) || r.converts === 'picture') && <Fit r={r} />}</span>
        <Icon name={open ? 'open' : 'right'} />
      </button>
      {open && <div class="offer-more"><p class="muted small wrap">{r.title}{!onTV && <><br />{strings.releases.from} <Sites r={r} /></>}</p>{go(r)}</div>}
    </div>
  );
}

// StreamPicker is the choice of a torrent for a movie, or for an episode. instead is for
// another one on a device that plays one (useTorrent). begin is the release to go on with at
// once: you only choose when that doesn't work. Without at it goes on where you were.
export function StreamPicker({ type, tmdbId, mediaId, title, season = 0, episode = 0, at, instead, begin, onClose }) {
  const [only, setOnly] = useState('');
  const [sort, setSort] = useState('best');
  const [open, setOpen] = useState('');
  const [showUnfit, setShowUnfit] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const [starting, setStarting] = useState(begin ? {} : null); // {id, status}: for another device it starts here
  const [looks, setLooks] = useState(!begin);
  const here = useRef(true), opened = useRef('');
  useEffect(() => () => { here.current = false; if (opened.current) drop(opened.current); }, []);

  const [self, setSelf] = useState(null); // what the TV this is can play
  const isSelf = instead ? !instead.on : onTV;
  useEffect(() => { if (isSelf) tvPlayer(false).then(setSelf); }, [isSelf]);

  const to = usePlayer();
  const { devices, loaded } = useTVs();
  const there = to && (devices.find((d) => d.id === to.id) || devices.find((d) => d.name === to.name));
  const elsewhere = to || !can('watch');
  const params = new URLSearchParams({ type, tmdbId });
  if (mediaId) params.set('mediaId', mediaId);
  if (type === 'tv') { params.set('season', season); params.set('episode', episode); }
  if (isSelf) params.set('device', JSON.stringify(self));
  else if (instead) params.set('on', instead.on);
  else if (elsewhere) params.set('on', isScreen(to?.id) ? to.id : there?.id || fromChrome); else params.set('device', JSON.stringify(thisDevice(false, true)));
  const known = isSelf ? !!self : instead || !to || isScreen(to.id) || loaded; // which TV that is
  const { data, error, loading } = useSearch(known && looks ? `/streams/search?${params}` : null);

  const start = async (r) => {
    if (busy) return;
    if (!instead && elsewhere && !to) { openPlayers(); return; }
    setErr(null); setBusy(true);
    try {
      const { id } = await api.quiet('POST', '/streams', { id: r.id, instead: instead?.stream });
      if (!here.current) { drop(id); return; }
      if (!instead && !to) { came = /^#\/(tmdb|media)\//.test(location.hash); onClose(); playStream(id, at); return; }
      opened.current = id;
      setStarting({ id });
      const goes = () => here.current && opened.current === id;
      if (!await untilReady(id, (status) => setStarting({ id, status }), goes)) return;
      if (instead ? (await instead.change(id), true) : await playStream(id, at)) { opened.current = ''; if (here.current) onClose(); return; }
    } catch (e) { if (here.current) setErr(e); }
    if (!here.current) return;
    if (opened.current) drop(opened.current);
    opened.current = '';
    setLooks(true); setStarting(null); setBusy(false);
  };
  useEffect(() => { if (begin) start({ id: begin }); }, []);
  const other = () => { if (opened.current) drop(opened.current); opened.current = ''; setLooks(true); setStarting(null); setBusy(false); };

  const all = data?.releases || [];
  const fit = all.filter((r) => !r.unfit), unfit = all.filter((r) => r.unfit);
  const qualities = [...new Set(fit.map(quality))].filter(Boolean);
  const [best, ...others] = only ? fit.filter((r) => quality(r) === only) : fit;
  const waiting = data?.waiting || [];
  const failed = [...new Set((data?.errors || []).map((e) => e.split(': ')[0]))];
  const done = data && (!waiting.length || !!error);
  const none = done && !fit.length;
  const unfitOpen = showUnfit || (none && unfit.length > 0);
  const go = (r) => <button class="primary" disabled={busy} onClick={() => start(r)}><Icon name="play" size={16} />{r.unfit ? w.tryIt : w.title}</button>;
  const row = (r) => <Row key={r.id} r={r} open={open === r.id} onToggle={() => setOpen(open === r.id ? '' : r.id)} go={go} />;

  return (
    <Modal title={w.title} about={`${title}${episode ? `, ${epCode(season, episode)}` : ''}`} class="picker releases-picker" onClose={onClose}>
      {/* An LG TV plays by itself. It opens no other sites, so they are left out there. */}
      {!instead && !onTV && <div class="picker-bar">
        <button type="button" class="plays-on" disabled={!!starting} onClick={() => openPlayers()}>
          <Icon name={to ? 'casting' : 'devices'} size={20} />
          <span class="grow"><span class="muted small block">{w.playsOn}</span><strong>{to?.name || (elsewhere ? w.chooseDevice : strings.play.thisDevice)}</strong></span>
          <span class="link">{w.change}</span>
        </button>
      </div>}
      {starting ? <StreamStarts status={starting.status} onOther={other} /> : <>
        {qualities.length > 1 && (
          <div class="picker-bar"><Seg label={strings.play.quality} value={only} onChange={(v) => { setOnly(v); setOpen(''); }}
            options={[['', fill(strings.releases.allQualities, { n: fit.length })], ...qualities.map((x) => [x, fill(strings.releases.ofQuality, { quality: x, n: fit.filter((r) => quality(r) === x).length })])]} /></div>
        )}
        {data?.sites > 0 && !error && <div class="picker-bar"><SearchStatus sites={data.sites} waiting={waiting} failed={failed} /></div>}
        <div class="picker-list">
          <Failed error={error || err} />
          {(loading || !known) && <div class="release-wait" role="status"><div class="spinner" /><p class="muted">{strings.common.searching}</p></div>}
          {done && failed.length > 0 && <WentWrong errors={data.errors} />}
          {best && (
            <div class="best">
              <div class="best-head"><b>{quality(best) || '?'}</b><span class="tag have">{only ? fill(w.bestIn, { quality: only }) : w.best}</span></div>
              <div><strong>{kind(best)}</strong><span class="muted small block">{size(best)}{!onTV && <> · <Sites r={best} /></>}</span><Fit r={best} /></div>
              <span class="muted small wrap">{best.title}</span>
              {go(best)}
            </div>
          )}
          {others.length > 0 && (
            <>
              <div class="offers-head"><span class="muted small">{fill(others.length === 1 ? w.morePlays : w.morePlay, { n: others.length })}</span>
                <select aria-label={strings.common.sort} value={sort} onChange={(e) => setSort(e.currentTarget.value)}>
                  <option value="best">{strings.releases.bestFirst}</option>
                  <option value="seeders">{strings.releases.mostSeeders}</option>
                  <option value="smallest">{w.smallest}</option>
                </select>
              </div>
              {[...others].sort(sorters[sort]).map(row)}
            </>
          )}
          {data && !done && !fit.length && <div class="best"><h3>{w.nothingYet}</h3><span class="muted">{strings.releases.showsUp}</span></div>}
          {none && <div class="best"><h3>{unfit.length ? w.nothingFits : w.nothing}</h3><span class="muted">{unfit.length ? w.otherDevice : w.nothingText}</span></div>}
          {unfit.length > 0 && (
            <div class="unfits">
              <button class="unfits-head" aria-expanded={unfitOpen} disabled={none} onClick={() => setShowUnfit(!showUnfit)}>
                {fill(unfit.length === 1 ? w.unfitOne : w.unfitMany, { n: unfit.length })}{!none && <Icon name={unfitOpen ? 'open' : 'right'} />}</button>
              {unfitOpen && <><p class="muted small">{w.unfitText}</p>{unfit.map(row)}</>}
            </div>
          )}
        </div>
      </>}
    </Modal>
  );
}

// ---------------------------------------------------------------- a series that isn't in the library

// StreamSeasons lists its seasons, which open to their episodes.
export function StreamSeasons({ tmdbId, seasons, onPick }) {
  const [open, setOpen] = useState(() => (seasons.length === 1 ? { [seasons[0].season_number]: true } : {}));
  return seasons.map((s) => {
    const n = s.season_number;
    return (
      <div class={`season ${open[n] ? 'open' : ''}`} key={n}>
        <div class="season-head">
          <SectionToggle open={!!open[n]} title={s.name} onToggle={() => setOpen({ ...open, [n]: !open[n] })}
            line={`${plural(s.episode_count, 'episode')}${s.air_date ? `, ${s.air_date.slice(0, 4)}` : ''}`} />
        </div>
        {open[n] && <Episodes path={`/tmdb/tv/${tmdbId}/season/${n}`} onPick={onPick} />}
      </div>
    );
  });
}

function Episodes({ path, onPick }) {
  const { data, error } = useFetch(path);
  if (!data) return error ? <Failed error={error} /> : <Spinner />;
  return (
    <div class="episodes">
      {data.map((e) => {
        const can = isStreamable(e);
        const name = e.title || `Episode ${e.episode}`;
        return (
          <div class={`ep ${can ? '' : 'future'}`} key={e.episode}>
            <StreamNumber e={e} name={name} onPick={can && (() => onPick(e))} />
            <span class="ep-main"><strong>{can && <span class="ep-no">{e.episode}. </span>}{name}</strong><span class="muted small">{e.airDate ? day(e.airDate) : strings.title.noAirDate}</span></span>
            {can && <StreamTag onPick={() => onPick(e)} />}
          </div>
        );
      })}
    </div>
  );
}

// StreamNumber is the number of an episode, which starts it when it can be streamed.
export const StreamNumber = ({ e, name, onPick }) => (onPick
  ? <button class="ep-num ep-play" aria-label={`${fill(w.part, { part: epCode(e.season, e.episode) })} ${name}`} title={w.title} onClick={onPick}><b>{e.episode}</b><Icon name="play" size={20} /></button>
  : <b class="ep-num">{e.episode}</b>);

export const StreamTag = ({ onPick }) => <button type="button" class="tag stream-tag" tabIndex={-1} aria-hidden="true" onClick={onPick}>{w.title}</button>;
