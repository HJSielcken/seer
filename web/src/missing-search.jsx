// What came of the search for something that is missing: why there is nothing
// yet, and when seer looks again.
import { Icon } from './icons.jsx';
import { finishAt, plural } from './format.js';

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

// onPick opens Pick download; without it there is no button.
export function MissingSearch({ state, outcome, onPick }) {
  if (!state) return null;
  if (state.busy) {
    return <div class="missing-search busy" role="status"><div class="spinner" /><div><strong>Searching…</strong><span class="muted small block">This can take a minute.</span></div></div>;
  }
  if (state.space) return <div class="missing-search"><h3>Not enough disk space</h3><span class="muted">It downloads once there is room.</span></div>;
  const next = state.next && <span class="muted">Next search {finishAt(new Date(state.next))}.</span>;
  if (!outcome) return next ? <div class="missing-search">{next}</div> : null;
  const { found, failed } = outcome;
  return (
    <div class="missing-search">
      <h3>{found ? 'Nothing fits your settings' : failed.length ? 'Nothing found' : 'No site has this yet'}</h3>
      {found > 0 ? <span>{summary(outcome)}</span> : failed.length > 0 && <span>No answer from {failed.join(' and ')}.</span>}
      {next}
      {found > 0 && onPick && <button class="primary" onClick={onPick}><Icon name="list" size={16} />Pick download</button>}
    </div>
  );
}
