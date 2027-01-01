// Finds titles by what you type. The app's copy is Find.kt in core/model, and FindTest runs the same searches through both.
// It imports nothing, so that test can run it as it is.

const letters = { ß: 'ss', æ: 'ae', œ: 'oe', ø: 'o', ł: 'l', đ: 'd', ð: 'd', þ: 'th', ı: 'i' };

/** Small letters without accents, and one space for whatever is between the words: "Spider-Man" is "spider man". */
export const plain = (text) => text.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f'’‘`´]/g, '').replace(/[ßæœøłđðþı]/g, (c) => letters[c])
  .replaceAll('&', ' and ').replace(/[^\p{L}\p{N}\p{M}]+/gu, ' ').trim();

// Whether words beside each other are this one when written together, as in "spiderman".
const joined = (title, word) => title.some((_, i) => {
  let all = '';
  for (let j = i; j < title.length && all.length < word.length; j++) all += title[j];
  return all === word;
});

// A word of one or two letters is in nearly every title, so it has to start a word there.
const has = (title, word) => (word.length < 3 ? title.some((t) => t.startsWith(word)) : title.some((t) => t.includes(word)) || joined(title, word));

/** How well a title fits what you typed: 4 starts with it, 3 has it, 2 has every word of it, 0 doesn't fit. */
export function fits(typed, title, other = '') {
  const q = plain(typed);
  if (!q) return `${title}\n${other}`.toLowerCase().includes(typed.trim().toLowerCase()) ? 3 : 0;
  const a = plain(title), b = plain(other);
  if (a.startsWith(q)) return 4;
  if (a.includes(q) || b.includes(q)) return 3;
  const words = `${a} ${b}`.split(' '), all = q.split(' ');
  return all.every((w) => has(words, w)) || joined(words, all.join('')) ? 2 : 0;
}

// How many typos a word may have. Another number is another title, not a typo.
const allowed = (word) => (word.length < 4 || /\p{N}/u.test(word) ? 0 : word.length < 8 ? 1 : 2);

// Letters that are wrong, missing, too many or swapped. From five letters on the start of a word will do, as you may still be typing it.
function typos(word, other) {
  let before = [], last = Array.from({ length: other.length + 1 }, (_, j) => j);
  for (let i = 1; i <= word.length; i++) {
    const row = [i];
    for (let j = 1; j <= other.length; j++) {
      row[j] = Math.min(last[j] + 1, row[j - 1] + 1, last[j - 1] + (word[i - 1] === other[j - 1] ? 0 : 1));
      if (i > 1 && j > 1 && word[i - 1] === other[j - 2] && word[i - 2] === other[j - 1]) row[j] = Math.min(row[j], before[j - 2] + 1);
    }
    before = last;
    last = row;
  }
  return word.length < 5 ? last[other.length] : Math.min(...last);
}

// The typos in what you typed if this is the title you meant, or Infinity when it can't be.
function off(typed, title, other) {
  const words = `${plain(title)} ${plain(other)}`.split(' ').filter(Boolean);
  const near = [...words, ...words.slice(1).map((w, i) => words[i] + w)];
  let all = 0;
  for (const w of plain(typed).split(' ')) {
    if (has(words, w)) continue;
    const n = Math.min(...near.map((x) => typos(w, x)));
    if (n > allowed(w)) return Infinity;
    all += n;
  }
  return all;
}

/** The titles that fit, in the order they come in. Only when none does, those that are the fewest typos away. */
export function findTitles(items, typed, guess = true) {
  const sure = items.filter((m) => fits(typed, m.title, m.originalTitle));
  if (sure.length || !guess || !plain(typed)) return sure;
  const near = items.map((m) => [off(typed, m.title, m.originalTitle || ''), m]);
  const least = near.reduce((n, [x]) => Math.min(n, x), Infinity);
  return least === Infinity ? [] : near.filter(([n]) => n === least).map(([, m]) => m);
}

/**
 * The titles you have by what you type, best match first. What TMDB found tells whether it can be a typo: when that has
 * a title spelled like this, you mean that one. So there is no guessing while waiting for it.
 */
export function inLibrary(library, typed, found = [], waiting = false) {
  if (!typed.trim()) return [];
  const score = (m) => fits(typed, m.title, m.originalTitle);
  return findTitles(library, typed, !waiting && !found.some((r) => fits(typed, r.title)))
    .map((m) => [score(m), m]).sort((a, b) => b[0] - a[0]).map(([, m]) => m);
}
