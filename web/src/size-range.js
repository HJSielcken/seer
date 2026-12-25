// The smallest and biggest size of a download, in MB per hour, as two handles
// on one line. The app's copy is SizeRange.kt in core/model, which says more.
import { fill, strings } from './strings.js';

export const stops = [
  0, 50, 100, 150, 200, 250, 300, 400, 500, 750, 1000, 1250, 1500, 2000, 2500, 3000, 4000, 5000, 6000, 7000, 8000, 10000, 12000, 15000, 20000, 25000, 30000, 40000, 50000, 60000, 80000,
];
export const last = stops.length;

export function place(mb, most) {
  if (!(mb > 0)) return most ? last : 0;
  let best = 1;
  for (let i = 2; i < last; i++) if (Math.abs(stops[i] - mb) < Math.abs(stops[best] - mb)) best = i;
  return best;
}

export const size = (at) => stops[at] ?? 0;

// limit keeps a handle on its side of the other one.
export const limit = (at, other, most) => (most ? Math.min(Math.max(at, other + 1), last) : Math.max(Math.min(at, other - 1), 0));

const gb = (mb, digits) => `${+(mb / 1000).toFixed(digits)} GB`;

export function text(min, max, digits = 1) {
  const f = strings.form;
  if (min > 0 && max > 0) return fill(f.sizeBetween, { min: gb(min, digits), max: gb(max, digits) });
  if (min > 0) return fill(f.sizeFrom, { size: gb(min, digits) });
  return max > 0 ? fill(f.sizeUpTo, { size: gb(max, digits) }) : null;
}
