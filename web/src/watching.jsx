// What you were watching: the row to go on from, and marking what you saw.
import { useState } from 'preact/hooks';
import { api, can, img } from './api.js';
import { useFetch } from './hooks.js';
import { Scroller } from './components.jsx';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { Menu } from './menu.jsx';
import { play, PlayerButton, watchHref } from './play-on.jsx';
import { StreamPicker } from './streams.jsx';
import { strings } from './strings.js';

const w = strings.play;

// left tells how much of something there is to go, for people.
export const left = (p) => {
  const m = Math.max(1, Math.round((p.duration - p.position) / 60));
  return `${m >= 60 ? `${Math.floor(m / 60)} h ${m % 60 ? `${m % 60} min` : ''}`.trim() : `${m} min`} left`;
};

// setWatched marks a title, a season or an episode.
export async function setWatched(mediaId, watched, part = {}) {
  await api.put('/play/watched', { mediaId, watched, ...part });
}

export function WatchedPart({ p }) {
  return <span class="watched-part" aria-hidden="true"><i style={{ width: `${(p.position / p.duration) * 100}%` }} /></span>;
}

export const useContinue = () => useFetch(can('watch') ? '/play/continue' : null, 60000, { keep: true });

// ContinueWatching draws what useContinue gives.
export function ContinueWatching({ data, reload }) {
  const [streams, setStreams] = useState(null); // what to stream: with its own torrent (begin), or another
  if (!data?.length && !streams) return null;
  const mark = async (x, watched) => {
    const part = x.streamed ? { type: x.type, tmdbId: x.tmdbId } : x.type === 'tv' ? { season: x.season, episode: x.episode } : {};
    try { await setWatched(x.mediaId, watched, part); reload(); } catch (e) { toast(e.message, true); }
  };
  const goOn = (x, at) => { if (x.streamed) setStreams({ ...x, at, begin: x.stream }); else play(x.mediaId, x, at); };
  const page = (x) => (x.mediaId ? `#/media/${x.mediaId}` : `#/tmdb/${x.type}/${x.tmdbId}`);
  return (
    <div class="row-section">
      <div class="going-head"><h2>{w.goOn}</h2><PlayerButton /></div>
      <Scroller name="continue" class="going">
        {(data || []).map((x) => (
          <div class="going-card" key={`${x.type}/${x.tmdbId}/${x.season}/${x.episode}`}>
            <a class="going-play" href={x.streamed ? page(x) : watchHref(x.mediaId, x)} onClick={(e) => { if (e.ctrlKey || e.metaKey || e.shiftKey) return; e.preventDefault(); goOn(x); }} aria-label={`${x.position ? w.resume : w.play} ${x.title} ${x.line}`}>
              <span class="going-picture">
                {(x.backdrop || x.poster) && <img src={img(x.backdrop || x.poster, 'w500')} alt="" loading="lazy" />}
                <Icon name="play" size={26} />
              </span>
              {x.position > 0 && <WatchedPart p={x} />}
            </a>
            <div class="going-foot">
              <a class="grow" href={page(x)}><strong>{x.title}</strong><span class="muted small">{[x.line, x.position ? left(x) : x.type === 'tv' ? w.nextEpisode : ''].filter(Boolean).join(', ')}</span></a>
              <Menu small label={`More for ${x.title}`} items={[
                x.position > 0 && { label: w.fromStart, icon: 'play', run: () => goOn(x, 0) },
                x.stream && { label: strings.stream.another, icon: 'list', run: () => setStreams(x) },
                { label: w.markSeen, icon: 'check', run: () => mark(x, true) },
                (x.type === 'movie' || x.streamed) && { label: w.forget, icon: 'x', run: () => mark(x, false) },
              ]} />
            </div>
          </div>
        ))}
      </Scroller>
      {streams && <StreamPicker {...streams} onClose={() => setStreams(null)} />}
    </div>
  );
}

// Starting something you saw again makes it unseen until you finish it.
export const isSeen = (p) => p.played && !p.position;

// watchedOf counts the episodes of a season you saw.
export const watchedOf = (eps, progress) => {
  const all = eps.filter((e) => progress(e));
  const n = all.filter((e) => isSeen(progress(e))).length;
  return n === 0 ? '' : n === eps.length ? 'watched' : `${n} watched`;
};
