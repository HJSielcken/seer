// What the web player and seer's own player on the TV (web/tv) share: reading
// and placing subtitles, and what can be skipped. It has to run in the old
// browser of a TV, so it stays small.
import { strings } from './strings.js';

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

const seconds = (t) => t.split(':').reduce((n, x) => n * 60 + Number(x), 0);

export function parseVTT(text) {
  const cues = [];
  text.replace(/\r\n?/g, '\n').split('\n\n').forEach((block) => {
    const lines = block.split('\n');
    const i = lines.findIndex((l) => l.includes('-->'));
    const m = i >= 0 && lines[i].match(/([\d:.]+)\s+-->\s+([\d:.]+)/);
    if (m) cues.push({ from: seconds(m[1]), to: seconds(m[2]), text: lines.slice(i + 1).join('\n') });
  });
  return cues;
}

const entities = { '&amp;': '&', '&lt;': '<', '&gt;': '>', '&nbsp;': '\u00a0', '&lrm;': '', '&rlm;': '' };

// styled makes elements of a cue, which only knows bold, italics and underline.
export function styled(text) {
  const open = [];
  return text.split(/(<[^>]*>)/).map((part, i) => {
    const tag = part.match(/^<(\/?)([a-z]*)/i);
    if (tag) {
      const name = tag[2].toLowerCase();
      if (['b', 'i', 'u'].includes(name)) { if (tag[1]) open.splice(open.lastIndexOf(name), 1); else open.push(name); }
      return null;
    }
    if (!part) return null;
    const plain = part.replace(/&[a-z]+;/g, (e) => entities[e] ?? e);
    return open.reduce((inside, T) => <T key={i}>{inside}</T>, plain);
  });
}

// screenBars are the bars on the screen: around the video and in it. A video that
// fills the screen loses what sticks out, bars first. The player of a TV may not
// tell the size of the video; then it is that of the file.
export function screenBars(box, video, own, fill, file) {
  const { width: w, height: h } = box;
  const [vw, vh] = video?.videoWidth ? [video.videoWidth, video.videoHeight] : [file?.width, file?.height];
  if (!w || !h || !vw || !vh) return { top: 0, bottom: 0 };
  const part = Math[fill ? 'max' : 'min'](1, (w * vh) / vw / h);
  const around = ((1 - part) / 2) * 100;
  return { top: Math.max(0, around + own.top * part), bottom: Math.max(0, around + own.bottom * part) };
}

const gap = 1;

// from the bottom of the picture up, or of the whole screen for text that can
// stand in the bars.
const range = (style, bars) => (style.avoidBars ? [bars.bottom, (100 - bars.top - bars.bottom) / 100] : [0, 1]);

// positionAt is the position that has the text start this far from the bottom of
// the screen, for dragging it.
export function positionAt(style, at, bars) {
  const [from, part] = range(style, bars);
  return Math.round(Math.min(90, Math.max(0, (at - from) / part)));
}

// placeSubtitle gives how far the bottom of a text of this height is from the
// bottom of the screen, everything in percent of the screen. It never lets
// text stand halfway in a black bar. The server does the same for a TV
// (Style.place in internal/play).
export function placeSubtitle(style, height, bars) {
  const [from, part] = range(style, bars);
  let at = from + style.position * part;
  const top = 100 - bars.top;
  if (bars.bottom > gap && at < bars.bottom + gap && (style.avoidBars || at + height > bars.bottom)) {
    at = !style.avoidBars && height + gap <= bars.bottom ? bars.bottom - height : bars.bottom + gap;
  }
  if (at + height > top && (bars.top <= gap || style.avoidBars || at < top)) at = top - height - (bars.top > gap ? gap : 0);
  return Math.max(at, 0);
}
