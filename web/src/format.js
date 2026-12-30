// Dates, times and episode labels as people read them.
import { bytes } from './api.js';
import { fill, strings } from './strings.js';

const pad = (n) => String(n).padStart(2, '0');

export const iso = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
export const addDays = (d, n) => { const x = new Date(d); x.setDate(x.getDate() + n); return x; };
export const clock = (d) => `${pad(d.getHours())}:${pad(d.getMinutes())}`;
export const today = () => iso(new Date());

/** The speed limits qBittorrent keeps to now, for under the switch that has streams keep to them too. */
export function limitsNow(t) {
  const f = strings.form, MB = 1 << 20;
  if (!t) return f.streamsLimitsHint;
  if (!t.dl_rate_limit && !t.up_rate_limit) return f.streamsLimitsNone;
  const limit = (n) => (!n ? f.noSpeedLimit : n < MB ? `${bytes(n)}/s` : `${(n / MB).toFixed(1).replace('.0', '')} MB/s`);
  return fill(f.streamsLimitsNow, { down: limit(t.dl_rate_limit), up: limit(t.up_rate_limit) });
}

export const ago = (t) => {
  const s = (Date.now() - new Date(t)) / 1000;
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  if (s < 86400 * 7) return `${Math.floor(s / 86400)} d ago`;
  return day(iso(new Date(t)));
};

// day turns 2026-12-23 into "23 December" (with the year when it isn't this one).
export const day = (s) => {
  if (!s) return '';
  const d = new Date(`${s.slice(0, 10)}T12:00:00`);
  if (isNaN(d)) return s;
  return d.toLocaleDateString('en-GB', { day: 'numeric', month: 'long', ...(d.getFullYear() !== new Date().getFullYear() && { year: 'numeric' }) });
};

// dateTime is a moment in full: "23 December, 14:03".
export const dateTime = (t) => (t ? `${day(iso(new Date(t)))}, ${clock(new Date(t))}` : undefined);

export const epCode = (season, episode) => `S${pad(season)}${episode ? `E${pad(episode)}` : ''}`;

// fileTitle names what is in a file: "The Wire S01E01 and S01E02", or the title of a movie.
export const fileTitle = (title, f) => (f.episodes.length ? `${title} ${f.episodes.map((e) => epCode(e.season, e.episode)).join(' and ')}` : title);

// dlEpisodes names what a download contains: " S01E08" or " S01 (10 ep)".
export const dlEpisodes = (d) => d.season == null ? '' :
  d.episodes?.length === 1 ? epCode(d.season, d.episodes[0]) : `${epCode(d.season)} (${d.episodes?.length || 0} ep)`;

// downloadOf is the download of just this entry of the calendar: the first one,
// or another version of what is in the library already.
export const downloadOf = (e, downloads) => downloads.find((d) => d.mediaId === e.mediaId && (
  e.kind !== 'episode' ? d.season == null
    : d.season === e.season && (e.episodes > 1 ? d.episodes?.length > 1 : d.episodes?.length === 1 && d.episodes[0] === e.episode)));
// progressLabel is what the bar of such a download says: "64%", or "4K version
// 64%" when e is in the library already ("4K 64%" where there is little room).
export const progressLabel = (e, d, short) => {
  const w = strings.home;
  if (!e.hasFile) return `${Math.floor(d.progress * 100)}%`;
  return fill(d.resolution ? (short ? w.versionShort : w.version) : (short ? w.newVersionShort : w.newVersion), { quality: qualityName(d), pct: Math.floor(d.progress * 100) });
};
// haveLabel is "You have it in 1080p", while another version downloads.
export const haveLabel = (e) => (e.resolution ? fill(strings.home.haveIn, { quality: qualityName(e) }) : strings.home.have);

// isPack is a whole season in one download, not a double episode.
export const isPack = (d) => d.season != null && d.episodes?.length !== 1 && !/s\d+[ ._-]*e\d+/i.test(d.title);

// epNumbers is the number of the episode in a download, or "1–6".
export const epNumbers = (d) => {
  const e = [...(d.episodes || [])].sort((a, b) => a - b);
  if (!e.length) return 'All';
  if (e.length === 1) return String(e[0]);
  return e.at(-1) - e[0] === e.length - 1 ? `${e[0]}–${e.at(-1)}` : e.join(', ');
};
export const seasonName = (n) => (n ? `Season ${n}` : 'Specials');

// finish is when a download is done, or null when unknown (qBittorrent
// reports 100 days for "never").
export const finish = (d) => (d.eta > 0 && d.eta < 8640000 ? new Date(Date.now() + d.eta * 1000) : null);
export const finishLabel = (t) => {
  if (!t) return '';
  if (iso(t) === today()) return clock(t);
  if (iso(t) === iso(addDays(new Date(), 1))) return `Tomorrow ${clock(t)}`;
  return `${t.toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric' })} ${clock(t)}`;
};

// finishAt is finishLabel inside a sentence: "at 23:01", "tomorrow at 00:15",
// or with 'around' in place of 'at'.
export const finishAt = (t, at = 'at') => {
  if (iso(t) === today()) return `${at} ${clock(t)}`;
  if (iso(t) === iso(addDays(new Date(), 1))) return `tomorrow ${at} ${clock(t)}`;
  return `on ${t.toLocaleDateString('en-GB', { weekday: 'long' })} ${at} ${clock(t)}`;
};

export const isLive = (d) => d.status === 'downloading' || d.status === 'queued' || d.status === 'completed';
// comingEpisodes are the episodes that are on their way, as 'season/number'.
export const comingEpisodes = (downloads) => new Set(downloads.filter(isLive).flatMap((d) => (d.episodes || []).map((e) => `${d.season}/${e}`)));

// canSearch tells whether something of a title of the library is missing that
// seer can look for now. It gets the answer of /media/{id}.
export const canSearch = ({ media: m, episodes, downloads, releases }) => {
  if (m.type === 'movie') return m.monitored && m.status !== 'available' && !downloads.some(isLive) && !releases?.searchFrom;
  const coming = comingEpisodes(downloads);
  return m.monitored && episodes.some((e) => e.season > 0 && !e.hasFile && e.monitored && e.airDate && e.airDate <= today() && !coming.has(`${e.season}/${e.episode}`));
};
// nextToCome is the next episode of a series to come out. TMDB (item) goes on
// naming one on the day it comes out, also when it is already in the library.
export const nextToCome = (item, episodes) => {
  const now = today();
  const theirs = item.next_episode_to_air;
  if (theirs?.air_date >= now && !episodes.some((e) => e.hasFile && e.season === theirs.season_number && e.episode === theirs.episode_number)) {
    return { season: theirs.season_number, episode: theirs.episode_number, airDate: theirs.air_date };
  }
  return episodes.filter((e) => e.season > 0 && !e.hasFile && e.airDate >= now)
    .sort((a, b) => a.airDate.localeCompare(b.airDate) || a.season - b.season || a.episode - b.episode)[0];
};
// Where a download stands, the same on every page.
export const isPaused = (d) => /^(paused|stopped)DL/.test(d.live?.state || '');
export const inTrouble = (d) => isLive(d) && !!(d.strikes > 0 || d.error || ['error', 'missingFiles', 'stalledDL'].includes(d.live?.state));
export const isRunning = (d) => (d.status === 'downloading' || d.status === 'queued') && !isPaused(d) && !inTrouble(d);

// finishText is when a download is ready, or why nobody knows.
export const finishText = (d) => {
  if (d.status === 'completed') return 'Importing';
  if (isPaused(d)) return 'Paused';
  const t = finish(d);
  if (t) return finishLabel(t);
  return inTrouble(d) ? 'Stuck' : 'Waiting';
};

// finishOn is finishText on a card that stands under date: just "10:40", or
// "Thu 03:03" when it is ready on another day.
export const finishOn = (d, date) => {
  const t = d.status === 'completed' || isPaused(d) ? null : finish(d);
  if (!t) return finishText(d);
  return iso(t) === date ? clock(t) : `${t.toLocaleDateString('en-GB', { weekday: 'short' })} ${clock(t)}`;
};

// What a release is, as the server reads it from its name: "4K" and "WEB-DL, x265".
export const qualityName = (r) => (r.resolution === '2160p' ? '4K' : r.resolution);
const sources = { bluray: 'Blu-ray', webdl: 'WEB-DL', webrip: 'WEBRip', remux: 'Remux', hdtv: 'HDTV', dvd: 'DVD' };
export const sourceName = (r) => sources[r.source] || r.source;
export const releaseKind = (r) => [sourceName(r), r.codec === 'av1' ? 'AV1' : r.codec].filter(Boolean).join(', ');

// bitRate turns bits per second into "8.2 Mb/s", or '' when unknown.
export const bitRate = (b) => (!b ? '' : b < 1e6 ? `${Math.round(b / 1000)} kb/s` : `${(b / 1e6).toFixed(1)} Mb/s`);
// playTime turns seconds into "2 h 50 min".
export const playTime = (s) => {
  if (!s) return '';
  const m = Math.round(s / 60);
  if (!m) return `${Math.round(s)} s`;
  return [m >= 60 && `${Math.floor(m / 60)} h`, m % 60 > 0 && `${m % 60} min`].filter(Boolean).join(' ');
};

export const plural = (n, one, many = one + 's') => `${Number(n).toLocaleString('en')} ${n === 1 ? one : many}`;

const names = new Intl.DisplayNames('en', { type: 'language' });
export const languageName = (code) => { try { return names.of(code); } catch { return code.toUpperCase(); } };

// match ranks text against every word typed; 0 means no match.
export function match(q, label, words = '') {
  if (!q) return 1;
  const l = label.toLowerCase();
  const all = `${l} ${words.toLowerCase()}`;
  if (!q.split(/\s+/).every((w) => all.includes(w))) return 0;
  return l.startsWith(q) ? 4 : l.includes(q) ? 3 : 2;
}

// inLibrary finds the titles you have by what you type, best match first.
export const inLibrary = (library, q) => (!q ? [] : library.map((m) => [match(q, m.title, m.originalTitle), m])
  .filter(([s]) => s).sort((a, b) => b[0] - a[0]).map(([, m]) => m));
