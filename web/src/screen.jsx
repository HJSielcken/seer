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

// skipShows is how long the button to skip something stays by itself. After that
// it shows along with the controls.
export const skipShows = 5000;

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

// readCues gets the lines of a subtitle. One in a torrent that comes in (live) has more of
// them later, so it looks again now and then. It gives what ends that.
const readAgain = 4000;
export function readCues(url, live, onCues, failed) {
  const stop = new AbortController();
  let timer, last;
  const read = async () => {
    try {
      const res = await fetch(url, { signal: stop.signal });
      if (!res.ok) throw 0;
      const text = await res.text();
      if (text !== last) onCues(parseVTT(last = text));
    } catch {
      if (!stop.signal.aborted && last === undefined) { last = ''; failed(); }
    }
    if (live && !stop.signal.aborted) timer = setTimeout(read, readAgain);
  };
  read();
  return () => { stop.abort(); clearTimeout(timer); };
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

// positionAt is the position that has the text start this far from the bottom of
// the screen, for dragging it.
export const positionAt = (at, bars) => Math.round(Math.min(90, Math.max(0, ((at - bars.bottom) / (100 - bars.top - bars.bottom)) * 100)));

// placeSubtitle gives how far the bottom of a text of this height is from the
// bottom of the screen, everything in percent of the screen. The position is a
// part of the picture, and the text stays inside it. The server does the same for
// a TV (Style.place in internal/play).
export function placeSubtitle(style, height, bars) {
  const top = 100 - bars.top;
  let at = bars.bottom + (style.position * (top - bars.bottom)) / 100;
  if (bars.bottom > gap) at = Math.max(at, bars.bottom + gap);
  if (at + height > top) at = top - height - (bars.top > gap ? gap : 0);
  return Math.max(at, 0);
}
