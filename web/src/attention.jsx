// Needs attention: downloads that failed and that seer can't replace itself.
import { useState } from 'preact/hooks';
import { api, can } from './api.js';
import { Thumb } from './components.jsx';
import { toast } from './dialog.jsx';
import { epNumbers, seasonName } from './format.js';
import { useFetch } from './hooks.js';
import { Releases } from './releases.jsx';

const why = {
  nothing: 'and seer found no other',
  off: 'and auto-download is off',
  space: 'and there is no disk space for another',
};
const part = (a) => (a.season == null ? '' : `${seasonName(a.season)}, ${a.episodes.length > 1 ? 'episodes' : 'episode'} ${epNumbers(a)}`);

export function Attention() {
  const { data, reload } = useFetch('/downloads/attention', 10000);
  const [picking, setPicking] = useState(null);
  const dismiss = async (a) => {
    try { await api.post('/downloads/dismiss', { ids: a.downloads }); } catch (e) { toast(e.message, true); }
    reload();
  };
  if (!data?.length) return null;
  return (
    <section class="attention">
      <h2>Needs attention</h2>
      {data.map((a) => (
        <article key={`${a.mediaId} ${a.season} ${a.why}`}>
          <Thumb path={a.posterPath} />
          <div class="grow">
            <a href={`#/media/${a.mediaId}`}><strong>{a.title}</strong></a>
            {part(a) && <div class="small">{part(a)}</div>}
            <div class="small bad"><strong>Download failed</strong>, {why[a.why]}</div>
            <div class="actions">
              {can('manage_library') && <button class="primary small" onClick={() => setPicking(a)}>Pick download</button>}
              <button class="plain small" title="Takes it off this list" aria-label={`Dismiss ${a.title}${part(a) ? `, ${part(a)}` : ''}`} onClick={() => dismiss(a)}>Dismiss</button>
            </div>
          </div>
        </article>
      ))}
      {picking && (
        <Releases mediaId={picking.mediaId} title={picking.title} season={picking.season || 0} episode={picking.episodes.length === 1 ? picking.episodes[0] : 0}
          onClose={() => setPicking(null)} onGrab={() => { setPicking(null); reload(); }} />
      )}
    </section>
  );
}
