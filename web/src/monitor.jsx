// What to monitor of a series: the choices, and the question behind Monitor.
import { useState } from 'preact/hooks';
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

export function MonitorOptions({ value, options, onChange }) {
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
