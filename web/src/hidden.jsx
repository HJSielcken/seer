// Titles you hid: hiding one, showing it again, and the page that lists them
// (#/profile/hidden). They are left out for you alone.
import { api } from './api.js';
import { useFetch } from './hooks.js';
import { BackButton, Error, Skeleton, Thumb, typeName } from './components.jsx';
import { toast } from './dialog.jsx';
import { ago } from './format.js';
import { fill, strings } from './strings.js';

const w = strings.hidden;

// setHidden hides a title or shows it again, and says so. r has its type,
// tmdbId and title.
export async function setHidden(r, on) {
  const path = `/hidden/${r.type}/${r.tmdbId}`;
  try {
    await (on ? api.put(path, {}) : api.del(path));
    toast(fill(on ? w.done : w.shown, { title: r.title }));
  } catch (e) { toast(e.message, true); }
}

// useHidden tells whether you hid a title. It is undefined until that is known.
export function useHidden(type, tmdbId) {
  return useFetch('/hidden').data?.some((h) => h.type === type && h.tmdbId === tmdbId);
}

export function HiddenPanel() {
  return (
    <div class="panel">
      <h2>{w.title}</h2>
      <p>{w.about}</p>
      <a class="button" href="#/profile/hidden">{w.manage}</a>
    </div>
  );
}

export function Hidden() {
  const { data, error } = useFetch('/hidden');
  return (
    <section class="narrow">
      <BackButton label={fill(strings.common.backTo, { page: strings.pages.profile })} href="#/profile" />
      <div class="page-head"><h1>{w.title}</h1><p class="lead">{w.about}</p></div>
      <Error error={error} />
      {!data && !error && <Skeleton kind="rows" />}
      {data && !data.length && <p class="muted">{w.nothing}</p>}
      <div class="rows" hidden={!data?.length}>
        {data?.map((h) => (
          <article class="row-item" key={h.type + h.tmdbId}>
            <Thumb path={h.posterPath} />
            <div class="grow">
              <div><a href={`#/tmdb/${h.type}/${h.tmdbId}`}><strong>{h.title}</strong></a> <span class="muted">{h.year || ''}</span></div>
              <div class="muted small">{typeName(h.type)} · {fill(w.since, { ago: ago(h.hiddenAt) })}</div>
            </div>
            <div class="actions"><button aria-label={`${w.unhide}: ${h.title}`} onClick={() => setHidden(h, false)}>{w.unhide}</button></div>
          </article>
        ))}
      </div>
    </section>
  );
}
