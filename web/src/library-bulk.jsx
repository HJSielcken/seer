// Changing several titles of the library at once.
import { useState } from 'preact/hooks';
import { api } from './api.js';
import { QualityDialog, qualityName } from './components.jsx';
import { ask, Modal, toast } from './dialog.jsx';
import { useFetch } from './hooks.js';
import { monitorChoices } from './monitor.jsx';
import { plural } from './format.js';

// each does something to every title, one after the other, and returns the
// ones it failed for.
async function each(titles, act, onStep) {
  const failed = [];
  for (const [i, m] of titles.entries()) {
    onStep(`Working on ${i + 1} of ${titles.length}…`);
    try { await act(m); } catch (e) { failed.push({ m, message: e.message }); }
  }
  return failed;
}

function MonitorDialog({ titles, onChoose, onClose }) {
  const [choice, setChoice] = useState('future');
  const series = titles.filter((m) => m.type === 'tv').length;
  return (
    <Modal title={`Turn on auto-download for ${plural(titles.length, 'title')}?`} class="ask" onClose={onClose}>
      {series > 0 && <p>Which episodes of the {series} series?</p>}
      {series > 0 && (
        <div role="radiogroup" aria-label="What to download of the series">
          {Object.entries(monitorChoices).map(([k, [label, hint]]) => (
            <label class="manage-option" key={k}>
              <input type="radio" name="bulk-monitor" checked={choice === k} onChange={() => setChoice(k)} />
              <span><strong>{label}</strong>{hint && <span class="muted small">{hint}</span>}</span>
            </label>
          ))}
        </div>
      )}
      <div class="actions"><button class="plain" onClick={onClose}>Cancel</button><button class="primary" onClick={() => onChoose(choice)}>Turn on</button></div>
    </Modal>
  );
}

function BulkQuality({ titles, onChoose, onClose }) {
  // Movies and series follow a list of their own in Settings. A title of each says which.
  const of = (type) => titles.find((m) => m.type === type)?.id;
  const movies = useFetch(of('movie') ? `/media/${of('movie')}` : null).data?.defaultResolutions;
  const series = useFetch(of('tv') ? `/media/${of('tv')}` : null).data?.defaultResolutions;
  const now = [movies, series].filter((l) => l?.length).map(qualityName);
  const inSettings = !now.length ? '' : now[1] && now[0] !== now[1] ? `Now ${now[0]} for movies, and ${now[1]} for series.` : `Now ${now[0]}.`;
  return <QualityDialog confirm about={`${plural(titles.length, 'title')}. Files you have stay.`} inSettings={inSettings} onSave={onChoose} onClose={onClose} />;
}

// BulkBar says how many titles are chosen and what you can do with them.
// onDone gets the ids it failed for, so those stay chosen.
export function BulkBar({ titles, total, onAll, onNone, onDone }) {
  const [asking, setAsking] = useState(''); // monitor or quality
  const [step, setStep] = useState(''); // how far a change is
  const none = !titles.length || !!step;
  const run = async (list, act, done) => {
    setAsking('');
    const failed = await each(list, act, setStep);
    setStep('');
    if (list.length > failed.length) toast(done(plural(list.length - failed.length, 'title')));
    if (failed.length) toast(`This failed for ${failed.map((f) => `${f.m.title} (${f.message.replace(/\.$/, '')})`).join(', ')}.`, true);
    onDone(failed.map((f) => f.m.id));
  };
  const patch = (body) => (m) => api.patch(`/media/${m.id}`, typeof body === 'function' ? body(m) : body);
  const remove = async () => {
    const v = await ask({ title: `Remove ${plural(titles.length, 'title')} from seer?`,
      text: `${titles.slice(0, 8).map((m) => m.title).join(', ')}${titles.length > 8 ? ` and ${titles.length - 8} more` : ''}. Files on disk are not touched.`,
      options: [{ label: 'Remove', value: true, kind: 'delete' }] });
    if (v) run(titles, (m) => api.del(`/media/${m.id}`), (n) => `${n} removed from seer.`);
  };
  return (
    <>
      <div class="savebar bulkbar" role="region" aria-label="Chosen titles">
        <span class="grow" role="status">{step || (titles.length ? `${titles.length} chosen` : 'Choose titles to change')}</span>
        {titles.length < total ? <button disabled={!!step} onClick={onAll}>All {total}</button> : <button disabled={none} onClick={onNone}>None</button>}
        <button disabled={none} onClick={() => setAsking('monitor')}>Auto-download on</button>
        <button disabled={none} onClick={() => run(titles, patch({ monitored: false }), (n) => `Auto-download is off for ${n}.`)}>Auto-download off</button>
        <button disabled={none} onClick={() => setAsking('quality')}>Quality</button>
        <button disabled={none} onClick={remove}>Remove</button>
      </div>
      {asking === 'monitor' && <MonitorDialog titles={titles} onClose={() => setAsking('')}
        onChoose={(choice) => run(titles, patch((m) => (m.type === 'tv' ? { monitored: true, monitor: choice } : { monitored: true })), (n) => `Auto-download is on for ${n}.`)} />}
      {asking === 'quality' && <BulkQuality titles={titles} onClose={() => setAsking('')} onChoose={(r) => run(titles, patch({ resolutions: r }), (n) => `Quality changed for ${n}.`)} />}
    </>
  );
}
