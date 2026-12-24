// What the player and the bar of a TV have in common.
import { useEffect, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch } from './hooks.js';
import { languageName } from './format.js';
import { fill, strings } from './strings.js';

export const clock = (s) => {
  s = Math.max(0, Math.floor(s || 0));
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = String(s % 60).padStart(2, '0');
  return h ? `${h}:${String(m).padStart(2, '0')}:${r}` : `${m}:${r}`;
};

const skipLabels = { intro: strings.play.skipIntro, recap: strings.play.skipRecap, credits: strings.play.skipCredits };
export const skipLabel = (s) => skipLabels[s.type];

// skipAt is what can be skipped now. The last credits only make way for a next
// episode. The Android app does the same (Playback.skipAt).
export const skipAt = (p, time) => p?.skips?.find((s) => time >= s.start && time < s.end - 1 && (!s.last || p.next));

// spoken is a time for a screen reader.
export const spoken = (s) => {
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = Math.floor(s % 60);
  return [h && `${h} hours`, m && `${m} minutes`, `${r} seconds`].filter(Boolean).join(' ');
};

export const qualityNames = { original: 'Original', '1080p': '1080p, 8 Mbps', '720p': '720p, 4 Mbps', '480p': '480p, 1.5 Mbps' };

// howSent tells what happens to the video on its way.
export const howSent = (p) => {
  const from = [p.resolution, p.hdr && 'HDR'].filter(Boolean).join(' ');
  return { '': `The file as it is, ${from}.`, container: `The original picture and sound, ${from}.`,
    sound: `The original picture, ${from}, with converted sound.`, picture: `Converted for this screen. The file is ${from}.` }[p.converts];
};

// ---------------------------------------------------------------- choices

// The languages somebody chose last are for the next title too.
const remembered = (k) => { try { return localStorage.getItem(`seer.${k}`) ?? undefined; } catch { return undefined; } };
export const remember = (k, v) => { try { localStorage.setItem(`seer.${k}`, v); } catch { /* private window */ } };
export const filled = () => remembered('fill') === '1';
export const choices = () => ({ audioLang: remembered('sound'), subtitleLang: remembered('subtitles'), quality: remembered('quality') });

export const trackName = (t) => {
  const lang = t.lang && languageName(t.lang);
  return lang && !t.name.toLowerCase().includes(lang.toLowerCase()) ? `${lang}, ${t.name}` : t.name;
};

// ---------------------------------------------------------------- subtitles

export const usualStyle = { size: 100, position: 6, avoidBars: true };

// A delay is in seconds and belongs to one subtitle of one file. Below zero the
// text comes earlier. The server keeps to the same steps (internal/play).
export const stepDelay = 0.25;
const maxDelay = 60;
export const cleanDelay = (d) => Math.min(maxDelay, Math.max(-maxDelay, d));
export const delayText = (d) => fill(strings.play.seconds, { n: `${d > 0 ? '+' : d < 0 ? '\u2212' : ''}${Math.abs(d)}` });

// canMove tells whether a subtitle is text, which seer puts where and when you
// want it.
export const canMove = (track) => !!track && !track.image;

const gap = 1;

// placeSubtitle gives how far the bottom of a text of this height is from the
// bottom of the screen, everything in percent of the screen. It never lets
// text stand halfway in a black bar. The server does the same for a TV
// (Style.place in internal/play).
export function placeSubtitle(style, height, bars) {
  let at = style.position;
  const top = 100 - bars.top;
  if (bars.bottom > gap && at < bars.bottom + gap && (style.avoidBars || at + height > bars.bottom)) {
    at = !style.avoidBars && height + gap <= bars.bottom ? bars.bottom - height : bars.bottom + gap;
  }
  if (at + height > top && (bars.top <= gap || style.avoidBars || at < top)) at = top - height - (bars.top > gap ? gap : 0);
  return Math.max(at, 0);
}

// ---------------------------------------------------------------- TVs

// useTVs follows what is on the TVs. Everybody on the page shares one question.
export function useTVs() {
  const [busy, setBusy] = useState(false);
  const { data, reload } = useFetch(can('cast') ? '/cast' : null, busy ? 2000 : 15000);
  const casts = data?.casts || [];
  useEffect(() => setBusy(casts.length > 0), [casts.length > 0]);
  return { devices: data?.devices || [], casts, reload };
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
