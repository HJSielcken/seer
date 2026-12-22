// What to monitor of a series: the choices, and the dialogs behind Monitor
// and Request.
import { useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch } from './hooks.js';
import { Badge, Error, Spinner } from './components.jsx';
import { Modal } from './dialog.jsx';
import { plural, today } from './format.js';

// Keys and meaning match internal/core/monitor.go. Specials are never included.
export const monitorChoices = {
  future: ['Future episodes', 'Only what still has to air, and new seasons.'],
  all: ['All episodes', 'Everything that has aired, and everything to come.'],
  missing: ['Missing episodes', 'What you don\'t have yet, and everything to come.'],
  first: ['First season', 'Only the first season.'],
  latest: ['Latest season', 'The latest season, and new ones.'],
};
export const monitorName = (k) => monitorChoices[k]?.[0].toLowerCase();

function MonitorOptions({ value, options, onChange }) {
  return (
    <div role="radiogroup" aria-label="What to monitor">
      {options.map(([k, label, hint]) => (
        <label class="manage-option" key={k}>
          <input type="radio" name="monitor" checked={value === k} onChange={() => onChange(k)} />
          <span><strong>{label}</strong><span class="muted small">{hint}</span></span>
        </label>
      ))}
    </div>
  );
}

// searchesFor counts the episodes seer starts looking for right away.
export function searchesFor(episodes, choice) {
  const now = today();
  const aired = episodes.filter((e) => e.season > 0 && e.airDate && e.airDate <= now);
  const first = Math.min(...episodes.filter((e) => e.season > 0).map((e) => e.season));
  const latest = Math.max(0, ...aired.map((e) => e.season));
  return aired.filter((e) => !e.hasFile && (
    choice === 'before' ? e.monitored
      : choice === 'future' ? e.airDate === now
      : choice === 'first' ? e.season === first
      : choice === 'latest' ? e.season === latest
      : true)).length;
}

// MonitorSeries asks what to monitor. onChoose gets a choice, or 'before' for
// what was monitored until the series was switched off.
export function MonitorSeries({ media, episodes, onChoose, onClose }) {
  const [choice, setChoice] = useState('future');
  const [busy, setBusy] = useState(false);
  const before = [...new Set(episodes.filter((e) => e.monitored && e.season > 0).map((e) => e.season))];
  const now = (k) => { const n = searchesFor(episodes, k); return n ? `Looks for ${plural(n, 'episode')} now.` : 'Nothing to look for now.'; };
  const options = Object.entries(monitorChoices).map(([k, [label, hint]]) => [k, label, `${hint} ${now(k)}`]);
  if (before.length) options.push(['before', 'As before', `Season${before.length > 1 ? 's' : ''} ${before.join(', ')}, as it was before you stopped monitoring. ${now('before')}`]);
  const go = async () => { setBusy(true); await onChoose(choice); setBusy(false); };
  return (
    <Modal label={`Monitor ${media.title}`} class="ask" onClose={onClose}>
      <h2>What do you want to monitor of {media.title}?</h2>
      <MonitorOptions value={choice} options={options} onChange={setChoice} />
      <div class="actions">
        <button class="primary" disabled={busy} onClick={go}>Monitor</button>
        <button class="plain" onClick={onClose}>Cancel</button>
      </div>
    </Modal>
  );
}

// SeasonList shows the seasons TMDB knows, with a checkbox when onToggle is set.
export function SeasonList({ seasons, episodes = [], picked, onToggle }) {
  const monitored = new Set(episodes.filter((e) => e.monitored).map((e) => e.season));
  const Row = onToggle ? 'label' : 'div';
  return (
    <div class="season-picks">
      {seasons.map((s) => (
        <Row key={s.season_number} class="pick">
          {onToggle && <input type="checkbox" checked={picked.includes(s.season_number)} onChange={() => onToggle(s.season_number)} />}
          <span class="grow"><strong>{s.name}</strong><span class="muted small">{plural(s.episode_count, 'episode')}{s.air_date ? `, ${s.air_date.slice(0, 4)}` : ''}</span></span>
          {monitored.has(s.season_number) && <Badge status="wanted" />}
        </Row>
      ))}
    </div>
  );
}

export const regularSeasons = (show) => (show?.seasons || []).filter((s) => s.season_number > 0);

// RequestSeries asks what to request of a series and requests it. onDone gets
// a sentence about what happens next.
export function RequestSeries({ tmdbId, title, onDone, onClose }) {
  const { data, error } = useFetch(`/tmdb/tv/${tmdbId}`);
  const [chosen, setChosen] = useState(null); // a Monitor choice, or 'seasons'
  const [picked, setPicked] = useState([]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const show = data?.show;
  // Only a series that is still running has future episodes to ask for.
  const running = !!show?.next_episode_to_air || ['Returning Series', 'In Production', 'Planned', 'Pilot'].includes(show?.status);
  const choice = chosen ?? (running ? 'future' : 'all');
  const bySeason = choice === 'seasons';
  const toggle = (n) => setPicked(picked.includes(n) ? picked.filter((x) => x !== n) : [...picked, n].sort((a, b) => a - b));
  const request = async () => {
    setBusy(true); setErr(null);
    try {
      await api.post('/requests', { type: 'tv', tmdbId: Number(tmdbId), seasons: bySeason ? picked : [], monitor: bySeason ? '' : choice });
      await onDone(!can('auto_approve') ? 'Requested. An admin will approve it soon.'
        : choice === 'future' ? 'Requested. seer gets new episodes when they air.' : 'Requested. seer is searching for it.');
    } catch (e) { setErr(e); setBusy(false); }
  };
  return (
    <Modal label={`Request ${title}`} class="ask" onClose={() => { if (!busy) onClose(); }}>
      <h2>What do you want to request of {title}?</h2>
      <Error error={err || (!data && error)} />
      {!data && !error && <Spinner />}
      {show && (
        <MonitorOptions value={choice} onChange={setChosen} options={[
          ...['future', 'all', 'first', 'latest'].map((k) => [k, ...monitorChoices[k]]),
          ['seasons', 'Pick seasons', 'Choose them yourself.'],
        ]} />
      )}
      {show && bySeason && <SeasonList seasons={regularSeasons(show)} episodes={data.library?.episodes} picked={picked} onToggle={toggle} />}
      <div class="actions">
        <button class="primary" disabled={busy || !show || (bySeason && !picked.length)} onClick={request}>{busy ? 'Working…' : 'Request'}</button>
        <button class="plain" disabled={busy} onClick={onClose}>Cancel</button>
      </div>
    </Modal>
  );
}
