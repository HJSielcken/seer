// The menu of one title of the library, in the order of the page of a title.
import { useState } from 'preact/hooks';
import { api, can } from './api.js';
import { betterChoices, qualityName, Thumb, typeName } from './components.jsx';
import { toast } from './dialog.jsx';
import { useFavoriteItem } from './favorite.js';
import { canSearch, epCode } from './format.js';
import { setHidden } from './hidden.jsx';
import { useFetch } from './hooks.js';
import { ItemMenu } from './menu.jsx';
import { play, useCanCast } from './play-on.jsx';
import { Report } from './problems.jsx';
import { Releases } from './releases.jsx';
import { fill, strings } from './strings.js';
import { isSeen, setWatched } from './watching.jsx';

const p = strings.play;
const w = strings.title;

// A series counts as soon as one of its episodes is there.
export const isPlayable = (m) => m.hasFile || m.episodeFiles > 0;

// onAct gets what to change (see useChange), 'pick', or 'report' with the episodes; onSelect starts a selection, where there is one.
function LibraryMenu({ m, at, onAct, onSelect, onClose }) {
  const manage = can('manage_library');
  const playable = isPlayable(m);
  const castable = useCanCast();
  const watchable = playable && (can('watch') || castable);
  const { data, error } = useFetch(watchable ? `/play/info/${m.id}` : null);
  const page = useFetch(manage || playable ? `/media/${m.id}` : null);
  const favorite = useFavoriteItem(m, playable);

  const wait = watchable && !data && !error;
  const next = data?.next;
  const canPlay = wait || !!next;
  const seen = data?.items.length > 0 && data.items.every(isSeen);
  // Until the page of the title is there, how it is doing tells what can be missing.
  const searchable = page.data ? canSearch(page.data) : page.loading && m.monitored && ['wanted', 'notfound', 'space', 'partial'].includes(m.status);
  const search = async () => {
    try { await api.post(`/media/${m.id}/search`); toast(fill(w.searchingFor, { title: m.title })); } catch (e) { toast(e.message, true); }
  };
  const mark = async () => {
    try { await setWatched(m.id, !seen); toast(fill(seen ? p.markedUnseen : p.markedSeen, { title: m.title })); } catch (e) { toast(e.message, true); }
  };
  return (
    <ItemMenu label={fill(strings.common.moreFor, { name: m.title })} at={at} onClose={onClose}
      head={<a class="grow" href={`#/media/${m.id}`} onClick={onClose}><Thumb path={m.posterPath} /><span class="grow"><strong>{m.title}</strong><span class="muted small">{[m.year, typeName(m.type)].filter(Boolean).join(' · ')}</span></span></a>}
      tools={[manage && onSelect && { label: strings.library.select, icon: 'select', run: onSelect }]}
      items={[
        canPlay && { label: next?.position ? p.resume : p.play, hint: m.type === 'tv' ? (next ? epCode(next.season, next.episode) : '…') : undefined, icon: 'play', disabled: wait, run: () => play(m.id, next) },
        next?.position > 0 && { label: p.fromStart, icon: 'play', run: () => play(m.id, next, 0) },
        can('watch') && canPlay && (wait || data.own) && { label: seen ? p.markUnseen : m.type === 'tv' ? p.markAllSeen : p.markSeen, icon: seen ? 'x' : 'check', disabled: wait, run: mark },
        m.links?.jellyfin && { label: w.openInJellyfin, icon: 'link', href: m.links.jellyfin },
        manage && { label: m.monitored ? w.turnOff : w.turnOn, icon: 'activity', run: () => onAct(m.monitored ? 'off' : 'on') },
        manage && m.type === 'movie' && { label: w.pick, icon: 'list', run: () => onAct('pick') },
        manage && searchable && { label: w.downloadNow, icon: 'search', disabled: !page.data, run: search },
        manage && { label: strings.quality.title, icon: 'settings', hint: m.resolutions?.length ? qualityName(m.resolutions) : strings.quality.asInSettings, run: () => onAct('quality') },
        manage && { label: strings.better.title, icon: 'up', hint: betterChoices[m.upgrades || ''][0], run: () => onAct('better') },
        playable && { label: w.report, icon: 'warn', disabled: !page.data, run: () => onAct('report', page.data.episodes) },
        favorite,
        { label: strings.hidden.hide, icon: 'hide', run: () => setHidden(m, true) },
        manage && { label: w.remove, icon: 'trash', danger: true, run: () => onAct('remove') },
      ]} />
  );
}

// useLibraryMenu is that menu on a page: openMenu(m, at) opens it, and menus is
// it with what it opens. act(m, what) changes a title (see useChange).
export function useLibraryMenu(act, onSelect) {
  const [menu, setMenu] = useState(null); // {m, at}: the title whose menu is open, and where
  const [open, setOpen] = useState(null); // {m, what, episodes}: pick a download, or report a problem
  const close = () => setOpen(null);
  return {
    openMenu: (m, at) => setMenu({ m, at }),
    menus: <>
      {menu && <LibraryMenu key={menu.m.id} m={menu.m} at={menu.at} onClose={() => setMenu(null)} onSelect={onSelect && (() => onSelect(menu.m))}
        onAct={(what, episodes) => (['pick', 'report'].includes(what) ? setOpen({ m: menu.m, what, episodes }) : act(menu.m, what))} />}
      {open?.what === 'pick' && <Releases mediaId={open.m.id} title={open.m.title} season={0} episode={0} onClose={close} onGrab={close} />}
      {open?.what === 'report' && <Report media={open.m} episodes={open.episodes} onClose={close} />}
    </>,
  };
}
