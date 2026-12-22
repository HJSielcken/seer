// What to monitor of a series: the choices, and the dialogs behind Monitor
// and Request.
import { useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch } from './hooks.js';
import { Error, Spinner } from './components.jsx';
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
    <div role="radiogroup" aria-label="What to download">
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
      : Array.isArray(choice) ? choice.includes(e.season)
      : true)).length;
}

// MonitorSeries asks what to download of a series. onChoose gets a choice,
// 'before' for what it was set to until it was switched off, or the seasons.
export function MonitorSeries({ media, episodes, onChoose, onClose }) {
  const [choice, setChoice] = useState('future');
  const [picked, setPicked] = useState([]);
  const [busy, setBusy] = useState(false);
  const before = [...new Set(episodes.filter((e) => e.monitored && e.season > 0).map((e) => e.season))];
  const now = (k) => { const n = searchesFor(episodes, k); return n ? `Looks for ${plural(n, 'episode')} now.` : 'Nothing to look for now.'; };
  const options = Object.entries(monitorChoices).map(([k, [label, hint]]) => [k, label, `${hint} ${now(k)}`]);
  if (before.length) options.push(['before', 'As before', `Season${before.length > 1 ? 's' : ''} ${before.join(', ')}, as it was before you turned auto-download off. ${now('before')}`]);
  options.push(['seasons', 'Pick seasons', 'Only the seasons you choose.']);
  const bySeason = choice === 'seasons';
  const seasons = [...new Set(episodes.map((e) => e.season))].filter((n) => n > 0).sort((a, b) => a - b).map((n) => {
    const eps = episodes.filter((e) => e.season === n);
    return { season_number: n, name: `Season ${n}`, episode_count: eps.length, air_date: eps.find((e) => e.airDate)?.airDate };
  });
  const go = async () => { setBusy(true); await onChoose(bySeason ? picked : choice); setBusy(false); };
  return (
    <Modal title={`What should seer download of ${media.title}?`} class="ask" busy={busy} onClose={onClose}>
      <MonitorOptions value={choice} options={options} onChange={setChoice} />
      {bySeason && <SeasonList seasons={seasons} picked={picked} onToggle={(n) => setPicked(toggled(picked, n))} />}
      <div class="actions">
        <button class="plain" disabled={busy} onClick={onClose}>Cancel</button>
        <button class="primary" disabled={busy || (bySeason && !picked.length)} onClick={go}>Turn on auto-download</button>
      </div>
    </Modal>
  );
}

const toggled = (list, n) => (list.includes(n) ? list.filter((x) => x !== n) : [...list, n].sort((a, b) => a - b));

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
          {monitored.has(s.season_number) && <span class="tag">Auto-download on</span>}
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
  const request = async () => {
    setBusy(true); setErr(null);
    try {
      await api.post('/requests', { type: 'tv', tmdbId: Number(tmdbId), seasons: bySeason ? picked : [], monitor: bySeason ? '' : choice });
      await onDone(!can('auto_approve') ? 'Requested. An admin will approve it soon.'
        : choice === 'future' ? 'Requested. seer gets new episodes when they air.' : 'Requested. seer is searching for it.');
    } catch (e) { setErr(e); setBusy(false); }
  };
  return (
    <Modal title={`What do you want to request of ${title}?`} class="ask" busy={busy} onClose={onClose}>
      <Error error={err || (!data && error)} />
      {!data && !error && <Spinner />}
      {show && (
        <MonitorOptions value={choice} onChange={setChosen} options={[
          ...['future', 'all', 'first', 'latest'].map((k) => [k, ...monitorChoices[k]]),
          ['seasons', 'Pick seasons', 'Choose them yourself.'],
        ]} />
      )}
      {show && bySeason && <SeasonList seasons={regularSeasons(show)} episodes={data.library?.episodes} picked={picked} onToggle={(n) => setPicked(toggled(picked, n))} />}
      <div class="actions">
        <button class="plain" disabled={busy} onClick={onClose}>Cancel</button>
        <button class="primary" disabled={busy || !show || (bySeason && !picked.length)} onClick={request}>{busy ? 'Working…' : 'Request'}</button>
      </div>
    </Modal>
  );
}
