// What Home shows of what is to come. The Android app's copy is ComingUp.kt in core/model.
import { dlEpisodes, downloadOf, finish, iso } from './format.js';

export const COLUMNS = 4; // cards beside each other on a computer
const TITLES = COLUMNS;
const DOWNLOADS = 2;

// comingUp has the next titles to come by month, however far away. A series is
// in it once, with its next episode, and what downloads stands on the day it is
// ready. With wide everything is a card, in one row; else the later titles are
// lines (rows) under the cards. more counts the downloads left out.
export function comingUp(entries, downloads, wide, now = new Date()) {
  const today = iso(now);
  const seen = new Set();
  // What comes today and downloads now is one card. What downloads before its
  // day is only a download.
  const coming = entries.filter((e) => e.date >= today).map((e) => ({ date: e.date, e, d: downloadOf(e, downloads) }))
    .filter((x) => (!x.d || x.date === today) && !seen.has(x.e.mediaId) && seen.add(x.e.mediaId));
  const taken = new Set(coming.map((x) => x.d?.id));
  const running = downloads.filter((d) => !taken.has(d.id)).map((d) => ({ date: finish(d) ? iso(finish(d)) : today, d }))
    .sort((a, b) => a.date.localeCompare(b.date) || (a.d.eta > 0 ? a.d.eta : Infinity) - (b.d.eta > 0 ? b.d.eta : Infinity) || 0);
  const first = running.slice(0, DOWNLOADS);
  const next = coming.slice(0, TITLES - (wide ? first.length : 0));
  const plain = next.filter((x) => !x.d);
  const cards = new Set([...first, ...next.filter((x) => x.d), ...plain.filter((x) => x.date.slice(0, 7) === plain[0].date.slice(0, 7)).slice(0, 2)]);
  const months = [];
  for (const x of [...first, ...next].sort((a, b) => a.date.localeCompare(b.date))) {
    const month = x.date.slice(0, 7);
    if (months.at(-1)?.month !== month) {
      const days = Math.round((new Date(`${x.date}T12:00:00`) - new Date(`${today}T12:00:00`)) / 864e5);
      months.push({ month, weeks: days < 14 ? 0 : Math.floor((days + 3) / 7), cards: [], rows: [] });
    }
    months.at(-1)[wide || cards.has(x) ? 'cards' : 'rows'].push(x);
  }
  return { months, more: running.length - first.length };
}

export const downloadAbout = (d) => dlEpisodes(d) || [d.mediaYear || '', d.mediaType === 'tv' ? 'Series' : 'Movie'].filter(Boolean).join(' · ');
