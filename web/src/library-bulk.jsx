// Changing several titles of the library at once.
import { useState } from 'preact/hooks';
import { api } from './api.js';
import { QualitySelect } from './components.jsx';
import { ask, Modal, toast } from './dialog.jsx';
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
      <p>seer looks for what is missing right away.{series > 0 ? ` What do you want of the ${series} series?` : ''}</p>
      {series > 0 && (
        <div role="radiogroup" aria-label="What to download of the series">
          {Object.entries(monitorChoices).map(([k, [label, hint]]) => (
            <label class="manage-option" key={k}>
              <input type="radio" name="bulk-monitor" checked={choice === k} onChange={() => setChoice(k)} />
              <span><strong>{label}</strong><span class="muted small">{hint}</span></span>
            </label>
          ))}
        </div>
      )}
      <div class="actions"><button class="plain" onClick={onClose}>Cancel</button><button class="primary" onClick={() => onChoose(choice)}>Turn on</button></div>
    </Modal>
  );
}

function QualityDialog({ titles, onChoose, onClose }) {
  const [resolutions, setResolutions] = useState([]);
  return (
    <Modal title={`Quality of ${plural(titles.length, 'title')}`} class="ask" onClose={onClose}>
      <p>This counts for what seer downloads from now on. Files you have stay.</p>
      <label class="field"><span class="field-label">Quality</span><QualitySelect value={resolutions} onChange={setResolutions} /></label>
      <div class="actions"><button class="plain" onClick={onClose}>Cancel</button><button class="primary" onClick={() => onChoose(resolutions)}>Save</button></div>
    </Modal>
  );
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
    if (list.length > failed.length) toast(`${plural(list.length - failed.length, 'title')} ${done}.`);
    if (failed.length) toast(`This failed for ${failed.map((f) => `${f.m.title} (${f.message})`).join(', ')}.`, true);
    onDone(failed.map((f) => f.m.id));
  };
  const patch = (body) => (m) => api.patch(`/media/${m.id}`, typeof body === 'function' ? body(m) : body);
  const remove = async () => {
    const v = await ask({ title: `Remove ${plural(titles.length, 'title')} from seer?`,
      text: `${titles.slice(0, 8).map((m) => m.title).join(', ')}${titles.length > 8 ? ` and ${titles.length - 8} more` : ''}. Files on disk are not touched.`,
      options: [{ label: 'Remove', value: true, kind: 'delete' }] });
    if (v) run(titles, (m) => api.del(`/media/${m.id}`), 'removed from seer');
  };
  return (
    <>
      <div class="savebar bulkbar" role="region" aria-label="Chosen titles">
        <span class="grow" role="status">{step || (titles.length ? `${titles.length} chosen` : 'Choose titles to change')}</span>
        {titles.length < total ? <button disabled={!!step} onClick={onAll}>All {total}</button> : <button disabled={none} onClick={onNone}>None</button>}
        <button disabled={none} onClick={() => setAsking('monitor')}>Auto-download on</button>
        <button disabled={none} onClick={() => run(titles, patch({ monitored: false }), 'no longer download by themselves')}>Auto-download off</button>
        <button disabled={none} onClick={() => setAsking('quality')}>Quality</button>
        <button disabled={none} onClick={remove}>Remove</button>
      </div>
      {asking === 'monitor' && <MonitorDialog titles={titles} onClose={() => setAsking('')}
        onChoose={(choice) => run(titles, patch((m) => (m.type === 'tv' ? { monitored: true, monitor: choice } : { monitored: true })), 'set to auto-download')} />}
      {asking === 'quality' && <QualityDialog titles={titles} onClose={() => setAsking('')} onChoose={(r) => run(titles, patch({ resolutions: r }), 'changed')} />}
    </>
  );
}
