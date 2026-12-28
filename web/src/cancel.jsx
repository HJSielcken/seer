// Cancelling downloads: one, a season or a whole series at once. seer would
// look for the same thing again, so it asks whether to find another version.
import { useState } from 'preact/hooks';
import { api } from './api.js';
import { Switch } from './components.jsx';
import { Modal, toast } from './dialog.jsx';
import { isPack, plural } from './format.js';
import { fill, strings } from './strings.js';

const w = strings.cancel;

function CancelDownloads({ items, title, about, onClose, reload }) {
  const [another, setAnother] = useState(false);
  const [busy, setBusy] = useState(false);
  const n = items.length;
  const pack = n === 1 && isPack(items[0]);
  const movie = items[0].mediaType === 'movie';
  // The same episode can come in twice, as a better version.
  const episodes = new Set(items.flatMap((d) => (d.episodes || []).map((e) => `${d.season}/${e}`))).size;
  const what = movie ? w.thisMovie : episodes === 1 ? w.thisEpisode : episodes ? fill(w.theseEpisodes, { n: episodes }) : w.someEpisodes;
  const auto = items.some((d) => d.auto);
  const go = async () => {
    setBusy(true);
    try {
      const { cancelled } = await api.post('/downloads/cancel', { ids: items.map((d) => d.id), another: auto && another });
      toast(fill(w.done, { downloads: plural(cancelled, 'download') }));
      onClose();
    } catch (e) { toast(e.message, true); setBusy(false); }
    reload();
  };
  return (
    <Modal title={title} about={about} class="ask" busy={busy} onClose={onClose}>
      {pack && episodes > 1 && <p>{fill(w.allInOne, { n: episodes })}</p>}
      {auto && <Switch label={n > 1 ? w.others : w.another} hint={fill(w.ifOff, { what })} checked={another} onChange={setAnother} />}
      <div class="actions">
        <button class="plain" disabled={busy} onClick={onClose}>{w.keep}</button>
        <button class={`delete ${busy ? 'busy' : ''}`} disabled={busy} onClick={go}>{busy ? <><i class="spinner" />{w.busy}</> : n > 1 ? fill(w.goMany, { n }) : pack ? w.goPack : w.go}</button>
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
