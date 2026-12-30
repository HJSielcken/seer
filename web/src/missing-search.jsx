// What came of the search for something that is missing: why there is nothing yet.
import { Icon } from './icons.jsx';
import { day, finishAt, plural } from './format.js';
import { fill, strings } from './strings.js';

// The server's reasons (internal/release and internal/core), as they follow a
// number: "3 with too few seeders". Those not listed read well as they are.
const phrases = {
  'cam/telesync': 'filmed in a cinema',
  'not enough seeders': 'with too few seeders',
  'unknown resolution': 'of unknown quality',
  'movie collection': 'with other movies too',
  'contains other seasons': 'with other seasons too',
  'no year in name': 'without a year in the name',
  'no info hash': "that can't be tracked",
  'has episodes you have': 'with episodes you have',
  'whole season': 'for the whole season',
  blocklisted: 'blocked',
  'blocklisted by name': 'blocked',
  'moved to another title before': 'moved to another title',
};
function phrase(reason) {
  const resolution = reason.match(/^resolution (\S+) not allowed$/)?.[1];
  if (resolution) return `in ${resolution === '2160p' ? '4K' : resolution}`;
  const word = reason.match(/^blocked word: (.+)$/)?.[1];
  return word ? `with "${word}" in the name` : phrases[reason] || reason;
}

// summary is "10 found: 7 filmed in a cinema, 3 dubbed in Ukrainian."
function summary({ found, reasons }) {
  const counts = new Map();
  for (const { reason, count } of reasons) counts.set(phrase(reason), (counts.get(phrase(reason)) || 0) + count);
  const all = [...counts];
  if (all.length === 1) return `${found} found, ${found === 1 ? '' : found === 2 ? 'both ' : 'all '}${all[0][0]}.`;
  const shown = all.slice(0, all.length > 3 ? 2 : 3);
  const rest = found - shown.reduce((n, [, count]) => n + count, 0);
  return `${found} found: ${shown.map(([text, count]) => `${count} ${text}`).join(', ')}${rest > 0 ? ` and ${plural(rest, 'other')}` : ''}.`;
}

// standing is what the card at the top of a title says while nothing of it is
// here or on its way: what it waits for, and what happens next. Of any other
// title it is null. out is how many episodes are missing that are out, manages
// whether you can do something about it. The app's is in TitleState.kt.
export function standing({ media: m, files = [], search, releases }, { active, episodes, out, manages }) {
  const w = strings.missing;
  if (!['wanted', 'notfound', 'space', 'waiting', 'unmonitored'].includes(m.status) || m.hasFile || m.episodeFiles > 0 || files.length || episodes.some((e) => e.hasFile) || active.length) return null;
  if (m.status === 'unmonitored') return { title: w.notDownloaded, text: manages ? w.pickOrTurnOn : '' };
  if (m.status === 'waiting') return { title: strings.status.future, text: releases?.searchFrom ? fill(releases.estimated ? w.searchStartsLatest : w.searchStarts, { day: day(releases.searchFrom) }) : '' };
  if (search?.busy) return { title: w.searching, text: w.takes, busy: true };
  if (search?.space || m.status === 'space') return { title: w.noSpace, text: w.noSpaceText };
  const movie = m.type === 'movie';
  const outcomes = (search?.outcomes || []).filter((o) => (movie ? o.season === 0 : out.some((e) => e.season === o.season)));
  const found = outcomes.reduce((n, o) => n + o.found, 0);
  const failed = [...new Set(outcomes.flatMap((o) => o.failed))];
  return {
    title: !outcomes.length ? strings.status[m.status] : found ? w.nothingFits : failed.length ? w.nothingFound : w.noSite,
    text: [
      movie && found > 0 ? summary(outcomes[0]) : !found && failed.length > 0 && fill(w.noAnswer, { sites: failed.join(' and ') }),
      out.length > 0 && (out.length === 1 ? w.oneOut : fill(w.episodesOut, { n: out.length })),
      search?.next && new Date(search.next) > new Date() && fill(w.looksAgain, { time: finishAt(new Date(search.next)) }),
    ].filter(Boolean).join(' '),
  };
}

export const StandingCard = ({ title, text, busy }) => (busy
  ? <div class="missing-search busy" role="status"><div class="spinner" /><div><strong>{title}</strong><span class="muted small block">{text}</span></div></div>
  : <div class="missing-search"><h3>{title}</h3>{text && <span>{text}</span>}</div>);

// MissingSearch is what came of the search for what is missing of a season.
// onPick opens Pick download; without it there is no button.
export function MissingSearch({ state, outcome, onPick }) {
  if (!state) return null;
  if (state.busy) {
    return <div class="missing-search busy" role="status"><div class="spinner" /><div><strong>Searching…</strong><span class="muted small block">This can take a minute.</span></div></div>;
  }
  if (state.space) return <div class="missing-search"><h3>Not enough disk space</h3><span class="muted">It downloads once there is room.</span></div>;
  if (!outcome) return null;
  const { found, failed } = outcome;
  return (
    <div class="missing-search">
      <h3>{found ? 'Nothing fits your settings' : failed.length ? 'Nothing found' : strings.missing.noSite}</h3>
      {found > 0 ? <span>{summary(outcome)}</span> : failed.length > 0 && <span>No answer from {failed.join(' and ')}.</span>}
      {found > 0 && onPick && <button class="primary" onClick={onPick}><Icon name="list" size={16} />Pick download</button>}
    </div>
  );
}
