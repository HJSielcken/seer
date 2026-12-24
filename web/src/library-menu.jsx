// The menu of one title of the library, in the order of the page of a title.
import { useEffect, useState } from 'preact/hooks';
import { can } from './api.js';
import { chrome } from './chromecast.js';
import { qualityName, Thumb, typeName } from './components.jsx';
import { toast } from './dialog.jsx';
import { epCode } from './format.js';
import { useFetch } from './hooks.js';
import { ItemMenu } from './menu.jsx';
import { playOnTV } from './player.jsx';
import { choices, useTVs } from './playing.js';
import { fill, strings } from './strings.js';
import { isSeen, setWatched, watchHref } from './watching.jsx';

const p = strings.play;
const w = strings.title;

// playable is whether it has files. onAct gets what to change (see useChange),
// or 'pick' or 'tv' with what to play there; onSelect starts a selection.
export function LibraryMenu({ m, at, playable, onAct, onSelect, onClose }) {
  const manage = can('manage_library');
  const watchable = playable && (can('watch') || can('cast'));
  const { data, error } = useFetch(watchable ? `/play/info/${m.id}` : null);
  const { devices } = useTVs();
  // Chrome's script is asked for once the menu is there.
  const [chromeTVs, setChromeTVs] = useState(false);
  useEffect(() => setChromeTVs(!!chrome()), []);

  const wait = watchable && !data && !error;
  const next = data?.next;
  const canPlay = wait || !!next;
  const oneTV = devices.length === 1 && !chromeTVs && devices[0];
  const forTV = () => ({ mediaId: m.id, season: next.season, episode: next.episode, ...choices() });
  const seen = data?.items.length > 0 && data.items.every(isSeen);
  const mark = async () => {
    try { await setWatched(m.id, !seen); toast(fill(seen ? p.markedUnseen : p.markedSeen, { title: m.title })); } catch (e) { toast(e.message, true); }
  };
  return (
    <ItemMenu label={fill(strings.common.moreFor, { name: m.title })} at={at} onClose={onClose}
      head={<a class="grow" href={`#/media/${m.id}`} onClick={onClose}><Thumb path={m.posterPath} /><span class="grow"><strong>{m.title}</strong><span class="muted small">{[m.year, typeName(m.type)].filter(Boolean).join(' · ')}</span></span></a>}
      tools={[manage && { label: strings.library.select, icon: 'select', run: onSelect }]}
      items={[
        can('watch') && canPlay && { label: next?.position ? p.resume : p.play, hint: m.type === 'tv' ? (next ? epCode(next.season, next.episode) : '…') : undefined, icon: 'play', disabled: wait, run: () => { location.hash = watchHref(m.id, next); } },
        can('cast') && canPlay && (devices.length > 0 || chromeTVs) && { label: p.onTV, hint: oneTV ? oneTV.name : undefined, icon: 'cast', disabled: wait, run: () => (oneTV ? playOnTV(oneTV, forTV()) : onAct('tv', forTV)) },
        can('watch') && canPlay && (wait || data.own) && { label: seen ? p.markUnseen : m.type === 'tv' ? p.markAllSeen : p.markSeen, icon: seen ? 'x' : 'check', disabled: wait, run: mark },
        m.links?.jellyfin && { label: w.openInJellyfin, icon: 'link', href: m.links.jellyfin },
        manage && { label: m.monitored ? w.turnOff : w.turnOn, icon: 'activity', run: () => onAct(m.monitored ? 'off' : 'on') },
        manage && m.type === 'movie' && { label: w.pick, icon: 'list', run: () => onAct('pick') },
        manage && { label: strings.quality.title, icon: 'settings', hint: m.resolutions?.length ? qualityName(m.resolutions) : strings.quality.asInSettings, run: () => onAct('quality') },
        manage && { label: w.remove, icon: 'trash', danger: true, run: () => onAct('remove') },
      ]} />
  );
}
