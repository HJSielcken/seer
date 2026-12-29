// History: what happened, one row per title for each day. A row opens to its
// steps. The page of one title shows the steps right away.
import { useState } from 'preact/hooks';
import { bytes, can } from './api.js';
import { Drawer, Error, Facts, Filters, SectionToggle, Thumb } from './components.jsx';
import { addDays, clock, dateTime, day, epNumbers, iso, plural, qualityName, releaseKind, seasonName, sourceName, today } from './format.js';
import { titleHistoryPath } from './ahead.js';
import { useFetch } from './hooks.js';
import { Icon } from './icons.jsx';
import { strings } from './strings.js';
import { Releases } from './releases.jsx';

const kinds = {
  requested: ['Requested', 'plus'], approved: ['Approved', 'check'], declined: ['Declined', 'x'], withdrawn: ['Withdrawn', 'x'],
  grabbed: ['Download started', 'activity'], imported: ['Ready', 'play'], upgraded: ['New version', 'up'], subtitle: ['Subtitle added', 'subtitle'],
  failed: ['Download failed', 'warn'], removed: ['Removed from qBittorrent', 'trash'], cancelled: ['Cancelled', 'x'], deleted: ['Removed', 'trash'], waiting: ['Waiting for disk space', 'warn'],
  moved: ['Moved', 'out'], broken: ['Something broke', 'warn'], solved: ['Works again', 'check'], problem: ['Problem reported', 'warn'], answered: ['Problem answered', 'check'],
};
const label = (e) => kinds[e.kind]?.[0] || e.kind;
const icon = (e) => kinds[e.kind]?.[1] || 'info';
const isBad = (e) => ['failed', 'declined', 'broken'].includes(e.kind);

const filterKinds = {
  requests: 'requested,approved,declined,withdrawn',
  downloads: 'grabbed',
  ready: 'imported,upgraded,subtitle',
  failed: 'failed,removed,cancelled,waiting',
};
export const historyFilters = [['', 'All'], ['requests', 'Requests'], ['downloads', 'Downloads'], ['ready', 'Ready'], ['failed', 'Failed']];

const dayName = (d) => (d === today() ? 'Today' : d === iso(addDays(new Date(), -1)) ? 'Yesterday'
  : `${new Date(`${d}T12:00:00`).toLocaleDateString('en-GB', { weekday: 'long' })} ${day(d)}`);
const titleOf = (e) => e.title.replace(/ \(\d{4}\)$/, '');
const joined = (list) => list.filter(Boolean).join(' · ');

// partOf is the season or episodes of a release: "Season 27, episode 15".
const partOf = ({ season, episodes }) => (season == null ? ''
  : !episodes?.length ? seasonName(season) : `${seasonName(season)}, ${episodes.length > 1 ? 'episodes' : 'episode'} ${epNumbers({ episodes })}`);

// qualityOf is "1080p Blu-ray, x265" of a release.
const qualityOf = (r) => [qualityName(r), releaseKind(r)].filter(Boolean).join(r.source ? ' ' : ', ');

// byDay puts the events of a title on one day together, at the place of the
// newest. What isn't about a title goes by its name.
function byDay(events) {
  const days = new Map();
  events.forEach((e) => {
    const d = iso(new Date(e.at));
    if (!days.has(d)) days.set(d, new Map());
    const titles = days.get(d);
    const key = e.mediaId || e.title;
    titles.set(key, [...(titles.get(key) || []), e]);
  });
  return [...days].map(([d, titles]) => [d, [...titles.values()]]);
}

const many = { grabbed: 'downloads started', failed: 'downloads failed', upgraded: 'new versions', removed: 'removed from qBittorrent', cancelled: 'downloads cancelled' };

// summary is the last thing that happened that day, counted when it happened
// more than once. A subtitle only counts when there is nothing else.
function summary(events) {
  const last = events.find((e) => e.kind !== 'subtitle') || events[0];
  if (!last.release) return [label(last), last.detail];
  const same = events.filter((e) => e.kind === last.kind && e.release);
  const releases = same.map((e) => e.release);
  const seasons = [...new Set(releases.map((r) => r.season).filter((s) => s != null))].sort((a, b) => a - b);
  const where = seasons.length > 1 ? seasons.map((s) => (s ? `S${s}` : 'specials')).join(', ').replace(/, (?=[^,]*$)/, ' and ') : seasons.length ? seasonName(seasons[0]) : '';
  if (same.length === 1) {
    const [r] = releases;
    return [label(last), joined([partOf(r), last.kind === 'failed' ? r.note : [qualityName(r), r.season == null && sourceName(r)].filter(Boolean).join(' ')])];
  }
  if (last.kind === 'imported') {
    const episodes = new Set(releases.flatMap((r) => (r.episodes || []).map((n) => `${r.season} ${n}`)));
    const known = releases.every((r) => r.episodes?.length);
    return [known ? `${plural(episodes.size, 'episode')} ready` : 'Ready', where];
  }
  return [`${same.length} ${many[last.kind]}`, where];
}

const ended = { grabbed: 'started', imported: 'ready', failed: 'failed', cancelled: 'cancelled' };
const sentence = (text) => text.charAt(0).toUpperCase() + text.slice(1);

// Details is what an opened step says about its release, and for who manages
// downloads about the download.
function Details({ r, d }) {
  const [showFiles, setShowFiles] = useState(false);
  const [open, setOpen] = useState(false);
  const files = (d?.files || []).map((f) => <div class="history-file" key={f.name}><span class="wrap">{f.name}</span><span class="nowrap">{bytes(f.size)}</span></div>);
  return (
    <div class="history-details small">
      <p class="muted wrap">{r.name}</p>
      {d?.blocked && <p class="muted">Blocked, so seer won't pick it again.</p>}
      {files.length > 3 ? <Drawer small title={`Files in your library (${files.length})`} open={showFiles} onToggle={() => setShowFiles(!showFiles)}>{files}</Drawer>
        : files.length > 0 && <><strong>{files.length > 1 ? 'Files' : 'File'} in your library</strong>{files}</>}
      {d && (
        <Drawer small title="Technical details" open={open} onToggle={() => setOpen(!open)}>
          <Facts rows={[
            ['Indexer', d.indexer], ['Score', d.score], ['Size', bytes(d.size)], ['Added', dateTime(d.addedAt)],
            ['Save path', d.savePath, true], ['Content path', d.contentPath, true],
            ['Info hash', d.infoHash + (d.clientHash ? ` (qBittorrent id ${d.clientHash})` : ''), true],
          ]} />
        </Drawer>
      )}
    </div>
  );
}

// Step is one event. One about a release opens to its details.
function Step({ e, open: initial = false }) {
  const [open, setOpen] = useState(initial);
  const r = e.release;
  const d = e.download;
  const part = r && partOf(r);
  const failed = e.kind === 'failed';
  const head = (
    <>
      <span class="grow">
        {part && ended[e.kind] ? `${part} ${ended[e.kind]}` : joined([label(e), part])}
        <span class="muted small">{r ? joined([qualityOf(r), e.kind !== 'grabbed' && d?.size > 0 && bytes(d.size), !failed && r.note]) : e.detail}</span>
        {failed && r?.note && <span class="bad small">{sentence(r.note)}</span>}
      </span>
      <time title={dateTime(e.at)}>{clock(new Date(e.at))}</time>
    </>
  );
  return (
    <li class={isBad(e) ? 'bad' : ''}>
      <i><Icon name={icon(e)} size={14} /></i>
      {r ? <button class="history-step" aria-expanded={open} onClick={() => setOpen(!open)}>{head}<Icon name={open ? 'open' : 'right'} size={16} /></button>
        : <div class="history-step">{head}</div>}
      {r && open && <Details r={r} d={d} />}
    </li>
  );
}

const Steps = ({ events, open }) => <ul class="history-steps">{events.map((e) => <Step key={e.id} e={e} open={open} />)}</ul>;

function Title({ events }) {
  const [open, setOpen] = useState(false);
  const [last] = events;
  const [what, more] = summary(events);
  const poster = events.find((e) => e.posterPath)?.posterPath;
  const main = events.find((e) => e.kind !== 'subtitle') || last;
  const stuck = main.kind === 'failed' && main.release && last.mediaId > 0 && can('manage_library') ? main.release : null;
  const [picking, setPicking] = useState(false);
  return (
    <div class="history-title">
      <button class="history-head" aria-expanded={open} onClick={() => setOpen(!open)}>
        {poster ? <Thumb path={poster} /> : <span class="thumb"><Icon name={icon(last)} size={20} /></span>}
        <span class="grow">
          <strong>{titleOf(last) || label(last)}</strong>
          <span class="history-line small"><b class={isBad(main) ? 'bad' : ''}>{what}</b>{more && ` · ${more}`}</span>
        </span>
        <span class="history-end"><time title={dateTime(last.at)}>{clock(new Date(last.at))}</time><Icon name={open ? 'open' : 'right'} size={16} /></span>
      </button>
      {open && <Steps events={events} open={events.length === 1} />}
      {open && last.mediaId > 0 && (
        <div class="history-foot actions">
          {stuck && <button class="primary small" onClick={() => setPicking(true)}>Pick download</button>}
          <a class="button small" href={`#/media/${last.mediaId}`}>Open title</a>
        </div>
      )}
      {picking && stuck && (
        <Releases mediaId={last.mediaId} title={titleOf(last)} season={stuck.season || 0} episode={stuck.episodes?.length === 1 ? stuck.episodes[0] : 0}
          onClose={() => setPicking(false)} onGrab={() => setPicking(false)} />
      )}
    </div>
  );
}

// Day is what happened to one title on a day, on its page: the last of it, and
// opened its steps.
function Day({ name, events }) {
  const [open, setOpen] = useState(false);
  const [what, more] = summary(events);
  const main = events.find((e) => e.kind !== 'subtitle') || events[0];
  return (
    <div class={`season ${open ? 'open' : ''}`}>
      <div class="season-head">
        <SectionToggle open={open} title={name} line={isBad(main) ? <span class="bad">{joined([what, more])}</span> : joined([what, more])} onToggle={() => setOpen(!open)} />
      </div>
      {open && <Steps events={events} />}
    </div>
  );
}

const fewDays = 3;

// TitleHistory is what happened to one title, a row for each day. It starts
// with the last few.
export function TitleHistory({ mediaId }) {
  const [limit, setLimit] = useState(100);
  const [all, setAll] = useState(false);
  const { data, error } = useFetch(titleHistoryPath(mediaId, limit), 15000, { keep: true });
  const days = byDay(data || []);
  const older = data?.length >= limit;
  return (
    <div class="title-history">
      <Error error={error} />
      {data && !data.length && <p class="muted">{strings.history.nothing}</p>}
      {(all ? days : days.slice(0, fewDays)).map(([d, titles]) => <Day key={d} name={dayName(d)} events={titles.flat()} />)}
      {(all ? older : days.length > fewDays || older) && <button class="more-history" onClick={() => (all ? setLimit(limit + 100) : setAll(true))}>{strings.history.showMore}</button>}
    </div>
  );
}

// History lists everything. onFilter shows the choice of filters above the
// list.
export function History({ filter = '', onFilter }) {
  const [limit, setLimit] = useState(100);
  const q = new URLSearchParams({ limit });
  if (filter) q.set('kind', filterKinds[filter]);
  const { data, error } = useFetch(`/history?${q}`, 15000, { keep: true });
  return (
    <div class="history">
      {onFilter && <Filters label="Show" bare value={filter} onChange={onFilter} options={historyFilters} />}
      <Error error={error} />
      {data && !data.length && <p class="muted">Nothing yet.</p>}
      {byDay(data || []).map(([d, titles]) => (
        <section key={d}>
          <h3 class="history-day">{dayName(d)}</h3>
          {titles.map((events) => <Title key={events[0].mediaId || events[0].title} events={events} />)}
        </section>
      ))}
      {data && data.length >= limit && <button class="more-history" onClick={() => setLimit(limit + 100)}>Show more</button>}
    </div>
  );
}
