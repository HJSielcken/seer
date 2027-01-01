// What of a title can be streamed, the same as Streaming.kt in core/model.
import { today } from './format.js';
import { strings } from './strings.js';

// isStreamable is for an episode that is out and that the library lacks.
export const isStreamable = (e) => !e.hasFile && e.season > 0 && !!e.airDate && e.airDate <= today();

// nextToStream is the first one of those after what you watched last, but only when it is the next
// one to watch: not while the library has one before it that you haven't seen to the end. played has
// what of the series you watched, as in /play/info.
export function nextToStream(episodes, played = []) {
  const order = (e) => e.season * 10000 + e.episode;
  const last = Math.max(-1, ...played.filter((x) => x.played || x.position > 0).map(order));
  const seen = new Set(played.filter((x) => x.played && !x.position).map(order));
  const first = episodes.filter((e) => isStreamable(e) && order(e) > last).sort((a, b) => order(a) - order(b))[0];
  const waits = first && episodes.some((e) => e.hasFile && e.season > 0 && order(e) >= last && order(e) < order(first) && !seen.has(order(e)));
  return waits ? undefined : first;
}

// firstToStream is for a series that isn't in the library, of which only the seasons are known.
export const firstToStream = (seasons = []) => (seasons.some((s) => s.season_number === 1 && s.air_date && s.air_date <= today()) ? { season: 1, episode: 1 } : undefined);

// playsHow is how a release plays on the device, and mayFail tells whether that may go wrong.
export const mayFail = (r) => !!r.unfit || !!r.slow || !!r.few;
export function playsHow(r) {
  const w = strings.stream;
  return r.unfit || (r.slow && w.slow) || (r.few && w.few) || { container: w.fitsContainer, sound: w.fitsSound, picture: w.fitsPicture }[r.converts] || w.fits;
}

// readyFor is how many seconds are in memory, from where you watch.
export const readyFor = (s) => (s.size > 0 && s.seconds > 0 ? (s.ahead / s.size) * s.seconds : 0);
