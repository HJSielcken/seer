// Cancelling downloads: one, a season or a whole series at once. seer would
// look for the same thing again, so the question is what happens next.
import { useState } from 'preact/hooks';
import { api } from './api.js';
import { Modal, toast } from './dialog.jsx';
import { isPack, plural } from './format.js';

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
    ['off', `Turn auto-download off for ${what}`, `seer won't download ${movie || episodes === 1 ? 'it' : 'them'} again.${movie ? '' : ' Other episodes stay as they are.'}`],
    ['another', n > 1 ? 'Find other downloads' : 'Find another download',
      `seer blocks ${n > 1 ? `these ${n} releases` : pack ? 'this pack' : 'this release'} and searches again right away${pack ? ', for another pack or separate episodes' : ''}.`],
  ];
  const go = async () => {
    setBusy(true);
    const another = auto && next === 'another';
    try {
      const { cancelled } = await api.post('/downloads/cancel', { ids: items.map((d) => d.id), another });
      toast(`${plural(cancelled, 'download')} cancelled.${!cancelled || !auto ? '' : another ? ' seer is looking for something else.' : ` Auto-download is off for ${what}.`}`);
      onClose();
    } catch (e) { toast(e.message, true); setBusy(false); }
    reload();
  };
  return (
    <Modal title={title} about={about} class="ask" busy={busy} onClose={onClose}>
      <p>{pack && `This is one download with ${plural(episodes, 'episode')}, so they can only be cancelled together. `}
        What came in so far is deleted.{!movie && !pack && ' Episodes you already have stay.'}</p>
      {auto && (
        <div role="radiogroup" aria-label="What happens next">
          {choices.map(([k, label, hint]) => (
            <label class="manage-option" key={k}>
              <input type="radio" name="cancel-next" checked={next === k} onChange={() => setNext(k)} />
              <span><strong>{label}</strong><span class="muted small">{hint}</span></span>
            </label>
          ))}
        </div>
      )}
      <div class="actions">
        <button class="plain" disabled={busy} onClick={onClose}>Keep downloading</button>
        <button class="delete" disabled={busy} onClick={go}>{n > 1 ? `Cancel ${n} downloads` : pack ? 'Cancel season pack' : 'Cancel download'}</button>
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
