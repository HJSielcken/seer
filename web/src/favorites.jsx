// Your favorites (#/favorites): movies and series you marked in the menu of a
// title, or in an app of Jellyfin.
import { Card, Error, Seg, Skeleton } from './components.jsx';
import { useFetch, useParam } from './hooks.js';
import { useChange } from './library-bulk.jsx';
import { isPlayable, useLibraryMenu } from './library-menu.jsx';
import { PlayerButton } from './play-on.jsx';
import { pressable } from './press.js';
import { strings } from './strings.js';

const w = strings.favorites;

export function Favorites() {
  const favorites = useFetch('/favorites', 60000);
  const library = useFetch('/library', 15000);
  const [type, setType] = useParam('type');
  const { change, dialog } = useChange();
  const { openMenu, menus } = useLibraryMenu((m, what) => change([m], what));
  const ready = favorites.data && library.data;
  const error = favorites.error || library.error;
  const all = ready ? library.data.filter((m) => favorites.data.mediaIds.includes(m.id)).sort((a, b) => a.title.localeCompare(b.title)) : [];
  const items = all.filter((m) => !type || m.type === type);
  const n = (t) => all.filter((m) => !t || m.type === t).length;
  return (
    <section class="full">
      <div class="page-head favorites-head">
        <h1>{strings.pages.favorites}</h1>
        {all.length > 0 && <Seg label={strings.types.label} value={type} onChange={setType}
          options={[['', strings.common.all, null, n('')], ['movie', strings.types.movies, null, n('movie')], ['tv', strings.types.series, null, n('tv')]]} />}
        <PlayerButton />
      </div>
      <Error error={error} />
      {!ready && !error && <Skeleton kind="grid" n={12} />}
      <div class="grid one-line">
        {items.map((m) => (
          <div key={m.id} class="pickable pressable" {...pressable((at) => openMenu(m, at))}>
            <Card href={`#/media/${m.id}`} poster={m.posterPath} title={m.title} year={m.year} type={m.type} status={isPlayable(m) ? '' : m.status} />
          </div>
        ))}
      </div>
      {ready && !items.length && <p class="muted">{!favorites.data.own ? w.noAccount : all.length ? w.noneOfType : w.nothing}</p>}
      {menus}
      {dialog}
    </section>
  );
}
