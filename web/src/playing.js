// What the player and the bar of a TV have in common.
import { useEffect, useState } from 'preact/hooks';
import { api, can, img } from './api.js';
import { myID } from './device.js';
import { useFetch } from './hooks.js';
import { languageName } from './format.js';
import { fill, strings } from './strings.js';
import { usualLook } from './subtitle-look.js';
import { onTV } from './webos.js';

// titlePage is the page of what plays: that of the library, or the one of Search for a
// stream of something the library lacks. The same as Playback.route in core/model.
export const titlePage = (p) => (p.mediaId ? `#/media/${p.mediaId}` : p.tmdbId ? `#/tmdb/${p.titleType}/${p.tmdbId}` : '');

export { clock, placeSubtitle, skipAt, skipLabel } from './screen.jsx';

// spoken is a time for a screen reader.
export const spoken = (s) => {
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = Math.floor(s % 60);
  return [h && `${h} hours`, m && `${m} minutes`, `${r} seconds`].filter(Boolean).join(' ');
};

export const qualityNames = { original: 'Original', '1080p': '1080p, 8 Mbps', '720p': '720p, 4 Mbps', '480p': '480p, 1.5 Mbps' };

// howSent tells what happens to the video on its way.
export const howSent = (p) => {
  const from = [p.resolution, p.hdr && 'HDR'].filter(Boolean).join(' ');
  const names = { picture: from, device: p.on || strings.play.thisScreen };
  return fill(strings.play[{ '': 'asItIs', container: 'repackaged', sound: 'soundConverted', picture: 'converted' }[p.converts]], names);
};

// ---------------------------------------------------------------- choices

// The languages somebody chose last are for the next title too.
const remembered = (k) => { try { return localStorage.getItem(`seer.${k}`) ?? undefined; } catch { return undefined; } };
export const remember = (k, v) => { try { localStorage.setItem(`seer.${k}`, v); } catch { /* private window */ } };
export const filled = () => remembered('fill') === '1';
export const choices = () => ({ audioLang: remembered('sound'), subtitleLang: remembered('subtitles'), quality: remembered('quality') });

const words = strings.subtitles;
export const subtitleSources = { embedded: words.embedded, sidecar: words.sidecar, torrent: words.fromTorrent, downloaded: words.downloaded, cleaned: words.tagsRemoved.replace(/\.$/, ''), edited: words.edited };

// trackHint tells subtitles in the same language apart. Of a track in the video
// nobody knows whether it is for the hearing-impaired without reading it all.
export const trackHint = (t) => (t.image ? strings.play.image
  : [subtitleSources[t.source], t.tags === 'in' && t.source && t.source !== 'embedded' && strings.play.hearing].filter(Boolean).join(', '));

export const qualityOptions = (p) => p.qualities.map((q) => [q, qualityNames[q], q === 'original' ? strings.play.originalHint : '']);

export const trackName = (t) => {
  if (t.label) return t.label;
  const lang = t.lang && languageName(t.lang);
  return lang && !t.name.toLowerCase().includes(lang.toLowerCase()) ? `${lang}, ${t.name}` : t.name;
};

// ---------------------------------------------------------------- outside the page

// showPlaying gives the browser what it shows of the video outside the page: in
// the notification of a phone, on its lock screen, or for the media keys. It
// knows the time and the play button by itself. A browser only does this for
// what it plays, not for a TV. It returns how to end it.
export function showPlaying(p, { skip, seek, next }) {
  const media = navigator.mediaSession;
  if (!media || !window.MediaMetadata) return () => {};
  media.metadata = new MediaMetadata({ title: p.title, artist: p.line, artwork: p.poster ? [{ src: img(p.poster, 'w500'), sizes: '500x750', type: 'image/jpeg' }] : [] });
  const does = { seekbackward: () => skip(-10), seekforward: () => skip(30), seekto: (e) => seek(e.seekTime), nexttrack: p.next ? next : null };
  // A browser throws at a button it doesn't know.
  const set = (name, action) => { try { media.setActionHandler(name, action); } catch { /* without that one */ } };
  Object.entries(does).forEach(([name, action]) => set(name, action));
  return () => { media.metadata = null; Object.keys(does).forEach((name) => set(name, null)); };
}

// ---------------------------------------------------------------- subtitles

export const usualStyle = { size: 100, position: 6, ...usualLook };

// A delay is in seconds and belongs to one subtitle of one file. Below zero the
// text comes earlier. The server keeps to the same steps (internal/play).
export const stepDelay = 0.1;
const maxDelay = 60;
export const cleanDelay = (d) => Math.min(maxDelay, Math.max(-maxDelay, Math.round(d * 10) / 10)); // 0.1 + 0.2 is a bit more than 0.3
export const delayText = (d) => fill(strings.play.seconds, { n: `${d > 0 ? '+' : d < 0 ? '\u2212' : ''}${Math.abs(d)}` });

// canMove tells whether a subtitle is text, which seer puts where and when you
// want it.
export const canMove = (track) => !!track && !track.image;

// ---------------------------------------------------------------- TVs, and other phones and browsers

// castPath is what plays on the TVs, and on the other phones and browsers of who asks.
export const castPath = () => `/cast?self=${myID()}`;

// useTVs follows what is on them. Everybody on the page shares one question.
export function useTVs() {
  const [busy, setBusy] = useState(false);
  const { data, reload } = useFetch(can('cast') || (can('watch') && !onTV) ? castPath() : null, busy ? 2000 : 15000);
  const casts = data?.casts || [];
  useEffect(() => setBusy(casts.length > 0), [casts.length > 0]);
  return { devices: data?.devices || [], casts, off: !!data?.off, loaded: !!data, reload };
}

export const control = (tv, action, body) => api.post(`/cast/${tv}/${action}`, body);

// useNow counts on between two answers of the server.
export function useNow(cast) {
  const [, tick] = useState(0);
  const [at] = useState({});
  if (at.cast !== cast) { at.cast = cast; at.since = Date.now(); }
  const runs = cast?.state === 'playing';
  useEffect(() => {
    if (!runs) return;
    const t = setInterval(() => tick((n) => n + 1), 500);
    return () => clearInterval(t);
  }, [runs]);
  if (!cast) return 0;
  const now = cast.position + (runs ? (Date.now() - at.since) / 1000 : 0);
  return cast.play?.duration ? Math.min(now, cast.play.duration) : now;
}
