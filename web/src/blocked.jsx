// Blocked releases (#/activity/blocked): what seer won't download by itself,
// and why, by title.
import { useState } from 'preact/hooks';
import { api } from './api.js';
import { useFetch, useParam } from './hooks.js';
import { Drawer, Error, SearchField, Skeleton, Thumb } from './components.jsx';
import { ask, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { ago, plural } from './format.js';

function byTitle(list) {
  const out = new Map();
  list.forEach((b) => {
    if (!out.has(b.mediaId)) out.set(b.mediaId, { id: b.mediaId, title: b.mediaTitle || 'No longer in the library', year: b.mediaYear, poster: b.posterPath, items: [] });
    out.get(b.mediaId).items.push(b);
  });
  return [...out.values()];
}

export function Blocked() {
  const { data, error, reload } = useFetch('/blocked', 30000);
  const [q, setQ] = useParam('q', '', { replace: true });
  const [open, setOpen] = useState({});
  const words = q.trim().toLowerCase();
  const titles = byTitle((data || []).filter((b) => !words || `${b.mediaTitle}\n${b.title}\n${b.reason}`.toLowerCase().includes(words)));
  const unblock = async (query, done) => {
    try { await api.del(`/blocked?${new URLSearchParams(query)}`); toast(done); } catch (e) { toast(e.message, true); }
    reload();
  };
  const all = async (t) => {
    const n = data.filter((b) => b.mediaId === t.id).length;
    const of = t.id ? `of ${t.title}` : 'of titles that are no longer in the library';
    if (await ask({ title: `Unblock ${plural(n, 'release')}?`, text: `seer may download the blocked releases ${of} again.`, options: [{ label: 'Unblock all', value: true, kind: 'primary' }] })) {
      unblock({ media: t.id }, `${plural(n, 'release')} unblocked.`);
    }
  };
  return (
    <section class="narrow">
      <div class="page-head">
        <h1>Blocked releases</h1>
        <p class="lead">Releases that failed or that you turned down. seer skips them until you unblock them.</p>
        <div class="actions"><a class="button" href="#/activity"><Icon name="left" size={16} />Activity</a></div>
        {data?.length > 0 && <SearchField label="Search blocked releases" placeholder="Search by title, release or reason" value={q} onChange={setQ} />}
      </div>
      <Error error={error} />
      {!data && !error && <Skeleton kind="rows" />}
      {data && !titles.length && <p class="muted">{words ? `Nothing here matches “${q.trim()}”.` : 'Nothing is blocked.'}</p>}
      <div class="rows" hidden={!titles.length}>
        {titles.map((t) => {
          const shown = !!words || (open[t.id] ?? titles.length === 1);
          return (
            <article class="row-item blocked-title" key={t.id}>
              <Thumb path={t.poster} />
              <div class="grow">
                <div>{t.id ? <a href={`#/media/${t.id}`}><strong>{t.title}</strong></a> : <strong>{t.title}</strong>} <span class="muted">{t.year || ''}</span></div>
                <Drawer small title={plural(t.items.length, 'release')} open={shown} onToggle={() => setOpen({ ...open, [t.id]: !shown })}>
                  <ul class="blocked-list">
                    {t.items.map((b) => (
                      <li key={`${b.only ? b.mediaId : ""}${b.hash || b.name}`}>
                        <div class="grow">
                          <div class="wrap">{b.title || b.name || b.hash}</div>
                          <div class="muted small wrap">{[b.reason, b.name && 'every release with this name', ago(b.createdAt)].filter(Boolean).join(' · ')}</div>
                        </div>
                        <button aria-label={`Unblock ${b.title || b.name}`} onClick={() => unblock(b.only ? { hash: b.hash, media: b.mediaId } : b.hash ? { hash: b.hash } : { name: b.name }, 'Release unblocked.')}>Unblock</button>
                      </li>
                    ))}
                  </ul>
                </Drawer>
              </div>
              {t.items.length > 1 && !words && <div class="actions"><button onClick={() => all(t)}>Unblock all</button></div>}
            </article>
          );
        })}
      </div>
    </section>
  );
}
