// Cancelling downloads: one, a season or a whole series at once. seer would
// look for the same thing again, so the question is what happens next.
import { useState } from 'preact/hooks';
import { api } from './api.js';
import { Modal, toast } from './dialog.jsx';
import { isPack, plural } from './format.js';
import { strings } from './strings.js';

function CancelDownloads({ items, title, about, onClose, reload }) {
  const [next, setNext] = useState('off');
  const [busy, setBusy] = useState(false);
  const n = items.length;
  const pack = n === 1 && isPack(items[0]);
  const movie = items[0].mediaType === 'movie';
  // The same episode can come in twice, as a better version.
  const episodes = new Set(items.flatMap((d) => (d.episodes || []).map((e) => `${d.season}/${e}`))).size;
  const what = movie ? 'this movie' : episodes === 1 ? 'this episode' : episodes ? `these ${episodes} episodes` : 'these episodes';
  const auto = items.some((d) => d.auto);
  const choices = [
    ['off', `Don't download ${what} again`],
    ['another', n > 1 ? 'Find other downloads' : 'Find another download'],
  ];
  const go = async () => {
    setBusy(true);
    const another = auto && next === 'another';
    try {
      const { cancelled } = await api.post('/downloads/cancel', { ids: items.map((d) => d.id), another });
      toast(`${plural(cancelled, 'download')} cancelled.`);
      onClose();
    } catch (e) { toast(e.message, true); setBusy(false); }
    reload();
  };
  return (
    <Modal title={title} about={about} class="ask" busy={busy} onClose={onClose}>
      {pack && episodes > 1 && <p>All {episodes} episodes are in this one download.</p>}
      {auto && (
        <div role="radiogroup" aria-label="What happens next">
          {choices.map(([k, label]) => (
            <label class="manage-option" key={k}>
              <input type="radio" name="cancel-next" checked={next === k} onChange={() => setNext(k)} />
              <strong>{label}</strong>
            </label>
          ))}
        </div>
      )}
      <div class="actions">
        <button class="plain" disabled={busy} onClick={onClose}>Keep downloading</button>
        <button class={`delete ${busy ? 'busy' : ''}`} disabled={busy} onClick={go}>{busy ? <><i class="spinner" />{strings.cancel.busy}</> : n > 1 ? `Cancel ${n} downloads` : pack ? 'Cancel season pack' : 'Cancel download'}</button>
      </div>
    </Modal>
  );
}

// useCancel gives a function that asks, and the dialog to draw.
// what: {items, title, about}
export function useCancel(reload) {
  const [what, setWhat] = useState(null);
  return [setWhat, what && <CancelDownloads {...what} reload={reload} onClose={() => setWhat(null)} />];
}
