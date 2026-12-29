// Has the pages of the titles in view at hand: their texts and the pictures at
// the top, so a title opens complete. It looks at the links on the screen, so
// a new list or row needs nothing.
import { api, can, changes, img, session } from './api.js';
import { cached, keep, onClear, phone } from './hooks.js';

const REST = 300; // ms the page has to be still, so scrolling past loads nothing
const FRESH = 60000; // a page asks again when it opens anyway
const AT_ONCE = 2; // titles; what the page itself asks for comes first

// hero is the wide picture at the top of a title. A phone takes the smaller
// one, as the Android app does.
export const hero = (path) => img(path, phone.matches ? 'w780' : 'w1280');

const loaded = new Map(); // when, by the address of the page

async function get(path) {
  const before = cached(path);
  const change = changes.count;
  const data = await api.get(path);
  // The page itself may have a newer answer by now.
  if (change === changes.count && cached(path) === before) keep(path, data);
  return data;
}

const picture = (src) => { if (src && !navigator.connection?.saveData) new Image().src = src; };

// playPath is what can be played of a title, for who may.
export const playPath = (id) => (id && (can('watch') || can('cast')) ? `/play/info/${id}` : null);
export const titleHistoryPath = (id, limit = 100) => `/history?limit=${limit}&media=${id}`;
// What can't be played opens to manage, with its history.
const plays = async (id) => {
  const path = playPath(id);
  if (!(path && (await get(path))?.next)) await get(titleHistoryPath(id));
};

// films are the others of its collection.
const films = (type, tmdbId) => type === 'movie' && get(`/collections/of/${tmdbId}`);

async function load(page) {
  const [, kind, id, tmdbId] = page.split('/');
  if (kind === 'media') {
    const [data] = await Promise.all([get(page), plays(id)]);
    const m = data.media;
    picture(hero(m.backdropPath));
    picture(img(m.posterPath));
    const [{ movie, show }] = await Promise.all([get(`/tmdb/${m.type}/${m.tmdbId}`), films(m.type, m.tmdbId)]);
    if (!m.backdropPath) picture(hero((movie || show)?.backdrop_path));
    return;
  }
  const [{ movie, show, library }] = await Promise.all([get(page), films(id, tmdbId)]);
  const m = library?.media;
  picture(hero(m?.backdropPath || (movie || show)?.backdrop_path));
  picture(img(m?.posterPath || (movie || show)?.poster_path));
  if (m) await Promise.all([get(`/media/${m.id}`), plays(m.id)]);
}

const isInView = (el) => {
  const r = el.getBoundingClientRect();
  return r.width > 0 && r.bottom > 0 && r.right > 0 && r.top < innerHeight && r.left < innerWidth;
};

let queue = [];
let busy = 0;

function next() {
  while (busy < AT_ONCE && queue.length) {
    const page = queue.shift();
    loaded.set(page, Date.now());
    busy++;
    load(page).catch(() => {}).then(() => { busy--; next(); }); // the page itself says what is wrong
  }
}

// look takes what is in view now in place of what was before.
function look() {
  if (!session.user || document.hidden) return;
  const pages = [...document.querySelectorAll('a[href^="#/media/"], a[href^="#/tmdb/"]')].filter(isInView)
    .map((a) => a.getAttribute('href').slice(1).split('?')[0]);
  queue = [...new Set(pages)].filter((p) => !(Date.now() - loaded.get(p) < FRESH));
  next();
}

export function startAhead() {
  let timer;
  const soon = () => { clearTimeout(timer); timer = setTimeout(look, REST); };
  new MutationObserver(soon).observe(document.body, { childList: true, subtree: true });
  addEventListener('scroll', soon, { capture: true, passive: true }); // of rows too
  addEventListener('resize', soon);
}

// The answers are gone, or somebody else signs in.
onClear(() => { queue = []; loaded.clear(); });
