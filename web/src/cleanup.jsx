// Clean up: titles that could go. It only suggests; Manage files deletes.
import { useState } from 'preact/hooks';
import { api, bytes } from './api.js';
import { useFetch, useParam } from './hooks.js';
import { Error, Filters, Skeleton, Thumb } from './components.jsx';
import { toast } from './dialog.jsx';
import { ManageFiles } from './files.jsx';
import { Icon } from './icons.jsx';
import { day, isLive } from './format.js';

const names = (l) => (l.length > 1 ? `${l.slice(0, -1).join(', ')} and ${l[l.length - 1]}` : l[0]);

function why(s) {
  if (s.reason === 'watched') return `Watched by ${names(s.watchedBy)}${s.lastWatched ? `, last on ${day(s.lastWatched)}` : ''}.`;
  return s.lastWatched ? `Last watched on ${day(s.lastWatched)}.` : `Nobody watched it since it came on ${day(s.since)}.`;
}

export function Cleanup() {
  const { data, error, reload } = useFetch('/cleanup', 0);
  const [chosen, setShow] = useParam('show', 'all');
  const [managing, setManaging] = useState(null); // what the page of the title knows
  const [busy, setBusy] = useState(false);
  const views = { all: (s) => !s.keptBy, watched: (s) => !s.keptBy && s.reason === 'watched', unused: (s) => !s.keptBy && s.reason === 'unused', kept: (s) => !!s.keptBy };
  const show = views[chosen] ? chosen : 'all';
  const list = (data || []).filter(views[show]);
  const n = (k) => data?.filter(views[k]).length;
  const size = list.reduce((x, s) => x + s.size, 0);
  const again = async () => {
    setBusy(true);
    try { await api.get('/cleanup?refresh=1'); await reload(); } catch (e) { toast(e.message, true); }
    setBusy(false);
  };
  const manage = async (m) => { try { setManaging(await api.get(`/media/${m.id}`)); } catch (e) { toast(e.message, true); } };
  const keep = async (s) => {
    try {
      if (s.keptBy) await api.del(`/cleanup/${s.media.id}/keep`);
      else await api.put(`/cleanup/${s.media.id}/keep`, {});
      toast(s.keptBy ? `${s.media.title} can be suggested again.` : `${s.media.title} stays, and is no longer suggested.`);
    } catch (e) { toast(e.message, true); }
  };
  return (
    <section class="with-side">
      <div class="page-head"><h1>Clean up</h1>{size > 0 && <p class="lead">{bytes(size)} you could free.</p>}</div>
      <aside class="side-col" aria-label="Summary and filters">
        <Filters label="Show" value={show} onChange={setShow} options={[['all', 'All suggestions', n('all')], ['watched', 'Watched', n('watched')], ['unused', 'Not watched in a year', n('unused')], ['kept', 'Kept', n('kept')]]} />
        <p class="muted">Titles that everyone who started them has watched, or that nobody watched in a year, going by Jellyfin. Nothing is deleted until you do it yourself.</p>
        <div class="actions"><button disabled={busy} onClick={again}><Icon name="refresh" size={16} />{busy ? 'Checking…' : 'Check again'}</button></div>
      </aside>
      <div class="main-col">
        <Error error={error} />
        {!data && !error && <Skeleton kind="rows" />}
        {data && !list.length && <p class="muted">{show === 'kept' ? 'You kept nothing yet.' : 'Nothing to clean up.'}</p>}
        <div class="rows" hidden={!list.length}>
          {list.map((s) => (
            <article class="row-item" key={s.media.id}>
              <Thumb path={s.media.posterPath} />
              <div class="grow">
                <div><a href={`#/media/${s.media.id}`}><strong>{s.media.title}</strong></a> <span class="muted">{s.media.year || ''}</span></div>
                <div class="muted small">{why(s)}{s.keptBy ? ` Kept by ${s.keptBy}.` : ''}</div>
                {s.waiting.length > 0 && <div class="small warn"><Icon name="warn" size={16} /><span>Requested by {names(s.waiting)}, who {s.waiting.length > 1 ? 'haven\'t' : 'hasn\'t'} started it.</span></div>}
                {!s.files && <div class="muted small">seer doesn't know where its files are, so you can only delete it in Jellyfin.</div>}
              </div>
              {s.size > 0 && <b class="cleanup-size">{bytes(s.size)}</b>}
              <div class="actions">
                {s.files > 0 && <button class="danger" onClick={() => manage(s.media)}><Icon name="trash" size={16} />Manage files</button>}
                <button onClick={() => keep(s)}>{s.keptBy ? 'Suggest again' : 'Keep'}</button>
              </div>
            </article>
          ))}
        </div>
      </div>
      {managing && <ManageFiles media={managing.media} episodes={managing.episodes || []} downloads={(managing.downloads || []).filter(isLive).length} onClose={() => setManaging(null)} reload={reload} />}
    </section>
  );
}
