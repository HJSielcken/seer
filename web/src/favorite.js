// Marking a movie or series of the library as a favorite. Jellyfin keeps them,
// so its own apps show the same ones.
import { api } from './api.js';
import { toast } from './dialog.jsx';
import { useFetch } from './hooks.js';
import { fill, strings } from './strings.js';

const w = strings.favorites;

export async function setFavorite(m, on) {
  try {
    await (on ? api.put(`/favorites/${m.id}`, {}) : api.del(`/favorites/${m.id}`));
    toast(fill(on ? w.added : w.removed, { title: m.title }));
  } catch (e) { toast(e.message, true); }
}

// useFavoriteItem is the item of a menu that marks a title or takes that back.
// There is none for what isn't in Jellyfin yet, or without an account there.
export function useFavoriteItem(m, playable) {
  const { data, loading } = useFetch(m ? '/favorites' : null);
  const on = !!data?.mediaIds.includes(m?.id);
  if (!m || !(playable || on) || !(loading || data?.own)) return null;
  return { label: on ? w.remove : w.add, icon: on ? 'unheart' : 'heart', words: 'favourite like love star', disabled: !data, run: () => setFavorite(m, !on) };
}
