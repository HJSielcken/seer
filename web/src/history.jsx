// History: what happened, one row per title for each day. A row opens to its
// steps. The page of one title shows the steps right away.
import { useState } from 'preact/hooks';
import { Error, Filters, Thumb } from './components.jsx';
import { addDays, clock, dateTime, day, epNumbers, iso, plural, qualityName, releaseKind, seasonName, sourceName, today } from './format.js';
import { useFetch } from './hooks.js';
import { Icon } from './icons.jsx';

const kinds = {
  requested: ['Requested', 'plus'], approved: ['Approved', 'check'], declined: ['Declined', 'x'], withdrawn: ['Withdrawn', 'x'],
  grabbed: ['Download started', 'activity'], imported: ['Ready', 'play'], upgraded: ['New version', 'up'], subtitle: ['Subtitle added', 'subtitle'],
  failed: ['Download failed', 'warn'], removed: ['Torrent gone', 'trash'], deleted: ['Removed', 'trash'], waiting: ['Waiting for disk space', 'warn'],
  moved: ['Moved', 'out'], broken: ['Something broke', 'warn'], solved: ['Works again', 'check'], problem: ['Problem reported', 'warn'], answered: ['Problem answered', 'check'],
};
const label = (e) => kinds[e.kind]?.[0] || e.kind;
const icon = (e) => kinds[e.kind]?.[1] || 'info';
const isBad = (e) => ['failed', 'declined', 'broken'].includes(e.kind);

const filterKinds = {
  requests: 'requested,approved,declined,withdrawn',
  downloads: 'grabbed',
  ready: 'imported,upgraded,subtitle',
  problems: 'failed,removed,waiting,broken,solved,problem,answered',
};
export const historyFilters = [['', 'All'], ['requests', 'Requests'], ['downloads', 'Downloads'], ['ready', 'Ready'], ['problems', 'Problems']];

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

const many = { grabbed: 'downloads started', failed: 'downloads failed', upgraded: 'new versions', removed: 'torrents gone' };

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

const ended = { grabbed: 'started', imported: 'ready', failed: 'failed' };
// Step is one event. One about a release opens to its full name.
function Step({ e, open: initial }) {
  const [open, setOpen] = useState(initial);
  const r = e.release;
  const part = r && partOf(r);
  const head = part && ended[e.kind] ? `${part} ${ended[e.kind]}` : joined([label(e), part]);
  return (
    <li class={isBad(e) ? 'bad' : ''}>
      <i><Icon name={icon(e)} size={14} /></i>
      <div class="grow">
        {r ? <button aria-expanded={open} title={r.name} onClick={() => setOpen(!open)}>{head}</button> : head}
        <span class="muted small">{r ? joined([qualityOf(r), r.note]) : e.detail}</span>
        {r && open && <span class="muted small">{r.name}</span>}
      </div>
      <time title={dateTime(e.at)}>{clock(new Date(e.at))}</time>
    </li>
  );
}

const Steps = ({ events }) => <ul class="history-steps">{events.map((e) => <Step key={e.id} e={e} open={events.length === 1} />)}</ul>;

function Title({ events }) {
  const [open, setOpen] = useState(false);
  const [last] = events;
  const [what, more] = summary(events);
  const poster = events.find((e) => e.posterPath)?.posterPath;
  const bad = isBad(events.find((e) => e.kind !== 'subtitle') || last);
  return (
    <div class="history-title">
      <button class="history-head" aria-expanded={open} onClick={() => setOpen(!open)}>
        {poster ? <Thumb path={poster} /> : <span class="thumb"><Icon name={icon(last)} size={20} /></span>}
        <span class="grow">
          <strong>{titleOf(last) || label(last)}</strong>
          <span class="history-line small"><b class={bad ? 'bad' : ''}>{what}</b>{more && ` · ${more}`}</span>
        </span>
        <span class="history-end"><time title={dateTime(last.at)}>{clock(new Date(last.at))}</time><Icon name={open ? 'open' : 'right'} size={16} /></span>
      </button>
      {open && <Steps events={events} />}
      {open && last.mediaId > 0 && <div class="history-foot"><a class="button small" href={`#/media/${last.mediaId}`}>Open title</a></div>}
    </div>
  );
}

// History lists everything, or what happened to one title. onFilter shows the
// choice of filters above the list.
export function History({ mediaId, filter = '', onFilter }) {
  const [limit, setLimit] = useState(100);
  const q = new URLSearchParams({ limit });
  if (filter) q.set('kind', filterKinds[filter]);
  if (mediaId) q.set('media', mediaId);
  const { data, error } = useFetch(`/history?${q}`, 15000, { keep: true });
  return (
    <div class="history">
      {onFilter && <Filters label="Show" bare value={filter} onChange={onFilter} options={historyFilters} />}
      <Error error={error} />
      {data && !data.length && <p class="muted">Nothing yet.</p>}
      {byDay(data || []).map(([d, titles]) => (
        <section key={d}>
          <h3 class="history-day">{dayName(d)}</h3>
          {titles.map((events) => (mediaId ? <Steps key={d} events={events} /> : <Title key={events[0].mediaId || events[0].title} events={events} />))}
        </section>
      ))}
      {data && data.length >= limit && <button class="more-history" onClick={() => setLimit(limit + 100)}>Show more</button>}
    </div>
  );
}
