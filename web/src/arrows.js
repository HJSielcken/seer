// Moving around with the remote of a TV: the arrows go to what is nearest in that
// direction, OK presses it, holding OK opens its menu and Back goes back.
import { onTV, leave, remoteKey } from './webos.js';

const things = 'a[href]:not(.logo), button:not(:disabled, [tabindex="-1"]), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex="0"]';
export const typed = 'textarea, input:not([type=checkbox], [type=radio], [type=range], [type=file], [type=color])';

const box = (el) => el.getBoundingClientRect();
const isShown = (el) => { const b = box(el); return b.width > 0 && b.height > 0 && !el.closest('[inert]') && getComputedStyle(el).visibility !== 'hidden'; };

// layer is what the arrows stay in: what is on top of the page.
function layer() {
  const dialogs = document.querySelectorAll('dialog[open]');
  if (dialogs.length) return dialogs[dialogs.length - 1];
  return ['.item-menu', '.menu-items', '.player-panel:not(.watching)', '.player'].reduce((found, s) => found || document.querySelector(s), null) || document.body;
}

const all = (root) => [...root.querySelectorAll(things)].filter((el) => !el.matches('.skip') && isShown(el));

// row is the list around something that scrolls sideways.
const row = (el) => el.closest('.scroller');
const isSide = (el) => !!el.closest('.side');
// Settings has a menu of its own beside the page: up and down stay in one of the two.
const isSections = (el) => !!el.closest('.every-nav');

const gapOf = (a1, a2, b1, b2) => Math.max(0, b1 - a2, a1 - b2);

// nearest gives where an arrow leads from el.
function nearest(el, way, list) {
  const from = box(el), sideways = way === 'ArrowLeft' || way === 'ArrowRight', back = way === 'ArrowLeft' || way === 'ArrowUp';
  const mine = row(el);
  let best = null, least = Infinity;
  for (const to of list) {
    if (to === el || el.contains(to) || to.contains(el)) continue;
    const b = box(to), its = row(to);
    if (its && its !== mine) {
      // Of another row only what you see of it.
      const r = box(its), middle = (b.left + b.right) / 2;
      if (middle < r.left || middle > r.right) continue;
    }
    if (sideways && mine && its !== mine && !isSide(to)) continue;
    const slack = 0.3 * (sideways ? Math.min(from.width, b.width) : Math.min(from.height, b.height));
    const ahead = way === 'ArrowRight' ? b.left - from.right : way === 'ArrowLeft' ? from.left - b.right : way === 'ArrowDown' ? b.top - from.bottom : from.top - b.bottom;
    if (ahead < -slack) continue;
    const beside = sideways ? gapOf(from.top, from.bottom, b.top, b.bottom) : gapOf(from.left, from.right, b.left, b.right);
    if (sideways && beside > 60) continue; // left and right stay on their line
    const middles = sideways ? Math.abs(from.top + from.bottom - b.top - b.bottom) : Math.abs(from.left + from.right - b.left - b.right);
    const cost = Math.max(0, ahead) + beside * (sideways ? 4 : 0.25) + middles * 0.02 + (back ? 0.01 : 0);
    if (cost < least) { least = cost; best = to; }
  }
  return best;
}

// A TV opens its keyboard for any field that has the focus, also a read-only one,
// and it would cover the screen on the way past it. So until OK the focus is on what
// is around the field, and here() gives the field.
let field = null, around = null;
const here = () => (around && document.activeElement === around ? field : document.activeElement);

function stand(el) {
  const on = el.parentElement;
  field = el;
  around = on;
  on.tabIndex = -1;
  el.classList.add('here');
  on.addEventListener('blur', () => {
    on.removeAttribute('tabindex');
    el.classList.remove('here');
    if (field === el) field = around = null;
  }, { once: true });
  on.focus({ preventScroll: true });
}

// Whether the keyboard is open, and when that changed. A TV tells it.
let keyboard = null, keyboardAt = 0;

// go puts the focus on something.
function go(el, block = el.closest('dialog, .side, .menu-items, .player-panel') ? 'nearest' : 'center') {
  if (el.matches(typed)) { if (here() !== el || document.activeElement === el) stand(el); } else el.focus({ preventScroll: true });
  el.scrollIntoView({ block, inline: row(el) ? 'center' : 'nearest', behavior: 'smooth' });
}

// Two handles of one slider lie over each other: up and down go from one to the other.
function twin(el, way) {
  if (!el.matches('input[type=range]') || !/Up|Down/.test(way)) return null;
  const pair = [...el.parentElement.querySelectorAll(':scope > input[type=range]')];
  return pair[pair.indexOf(el) + (way === 'ArrowDown' ? 1 : -1)];
}

let inMain = null; // where you were on the page when you went to the menu

export function move(way) {
  const top = layer(), list = all(top), now = here();
  if (!list.includes(now)) { const first = start(top, list); if (first) go(first); return; }
  const other = twin(now, way);
  if (other) { go(other); return; }
  if (top === document.body) {
    const side = isSide(now);
    if (side && way === 'ArrowLeft') return;
    if (side && way === 'ArrowRight') {
      const main = list.filter((el) => !isSide(el));
      const to = main.includes(inMain) ? inMain : start(document.querySelector('main') || top, main);
      if (to) go(to);
      return;
    }
    const sections = isSections(now), page = list.filter((el) => isSide(el) === side && isSections(el) === sections);
    let to = nearest(now, way, page);
    if (!to && way === 'ArrowRight' && sections) to = list.find((el) => el.closest('.every-body'));
    if (!to && way === 'ArrowLeft' && now.closest('.every-body')) to = list.find((el) => el.matches('.every-nav .on')) || list.find(isSections);
    if (!to && way === 'ArrowLeft') {
      inMain = now;
      const menu = document.querySelector('.side nav .on') || list.find(isSide);
      if (menu) go(menu);
      return;
    }
    if (to && !scrollFirst(to, way)) go(to);
    else if (!to && !side) scroll(way);
    return;
  }
  const to = nearest(now, way, list);
  if (to) go(to); else if (top.matches('dialog, .player-panel')) scroll(way, scroller(top));
}

// scroller is what moves in a dialog.
const scroller = (top) => [top, ...top.querySelectorAll('*')].find((el) => el.scrollHeight > el.clientHeight + 4 && /auto|scroll/.test(getComputedStyle(el).overflowY));

function scroll(way, el = document.scrollingElement) {
  const by = { ArrowDown: 1, ArrowUp: -1 }[way];
  if (by && el) el.scrollBy({ top: by * innerHeight * 0.6, behavior: 'smooth' });
}

// What is more than a screen away is read past first: there is text in between.
function scrollFirst(to, way) {
  const b = box(to);
  if (way === 'ArrowDown' ? b.top < innerHeight * 1.6 : way === 'ArrowUp' ? b.bottom > -innerHeight * 0.6 : true) return false;
  scroll(way);
  return true;
}

// ---------------------------------------------------------------- where to begin

// Where you were on each page, for when you come back to it.
const left = new Map();
let last = null; // {el, name, at}: the last thing that had the focus

const nameOf = (el) => `${el.tagName} ${el.getAttribute('href') || ''} ${el.getAttribute('aria-label') || el.textContent.trim().slice(0, 60)}`;

// start is what gets the focus when nothing has it.
function start(top, list) {
  if (!list.length) return null;
  if (top.matches('.player')) return top.querySelector('.player-error .solid, .stream-starts button, .up-next .solid, .player-skip') || list.find((el) => el.closest('.timeline'));
  if (top.matches('dialog, .player-panel, .menu-items, .item-menu')) return top.querySelector('.sub-style [role=slider]') || list.find((el) => el.matches('[aria-checked=true], [aria-pressed=true]') && !el.closest('.theme')) || list.find((el) => !el.matches('[aria-label=Close]')) || list[0];
  const known = left.get(location.hash);
  const main = list.filter((el) => !isSide(el));
  return (known && main.find((el) => nameOf(el) === known)) || main.find((el) => el.closest('.every-body')) || main.find((el) => el.matches('.hero .primary, .going-play, .login input'))
    || main.find((el) => el.matches('.card, .slot, .rank-main, .result, .row-item a')) || main.find((el) => !el.matches('.back, input, select')) || main[0] || null;
}

// The focus is lost when a page or a part of it goes. It comes back at the same
// place, or where the new page begins.
let looking = 0, since = 0, before = null, arriving = false;
let button = null; // of the player, the last one you were at
function look() {
  if (looking) return;
  looking = setTimeout(() => {
    looking = 0;
    if (arriving && layer() === document.body && isSide(document.activeElement)) document.activeElement.blur();
    const now = document.activeElement, opened = layer() !== before;
    const closed = opened && before?.matches('.player-panel') && layer().matches('.player');
    before = layer();
    // Back at the button that opened it.
    if (closed && button?.isConnected && isShown(button)) { go(button); return; }
    // A browser begins a dialog at its first button, which closes it.
    if (opened && before.matches('dialog') && now?.matches('[aria-label=Close]')) { const to = start(before, all(before)); if (to) go(to); return; }
    if (now && now !== document.body && now.isConnected && !now.closest('[inert]')) return;
    const top = layer(), list = all(top);
    if (top.matches('.player.idle') && !top.querySelector('.player-skip, .up-next')) return;
    const main = top === document.body ? list.filter((el) => !isSide(el)) : list;
    if (!main.length) return;
    // Not to the buttons above a list that is still coming.
    if (top === document.body && document.querySelector('main .skels') && Date.now() - since < 2500) { look(); return; }
    // On the page you are still on: what is nearest to what went.
    if (top === document.body && !arriving && last && last.page === location.hash) {
      const { x, y } = last.at;
      const far = (el) => { const b = box(el); return Math.hypot(b.left - x, b.top - y); };
      go(main.find((el) => nameOf(el) === last.name) || main.reduce((a, b) => (far(b) < far(a) ? b : a)), 'nearest');
      return;
    }
    // A page you come back to may still be loading what you were at.
    const known = top === document.body && left.get(location.hash);
    if (known && !main.some((el) => nameOf(el) === known) && Date.now() - since < 2500) { look(); return; }
    const to = start(top, list);
    if (to) go(to, known ? 'center' : 'nearest');
  }, 120);
}

// What you pick in the menu is where you want to be.
function arrive() {
  if (!document.activeElement?.closest('.side, .sheet')) return;
  arriving = true;
  inMain = null;
  left.delete(location.hash);
  scrollTo(0, 0);
  look();
}

// ---------------------------------------------------------------- the keys

// choose lets you pick from a <select>, as the list a browser opens for it is
// made for a mouse.
let choose = () => {};
export const setChoose = (fn) => { choose = fn; };

function back() {
  const top = layer();
  if (top.matches('dialog')) { top.dispatchEvent(new Event('cancel', { cancelable: true })); return; }
  // Escape closes what is open, everywhere in seer.
  const e = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
  (document.activeElement || document.body).dispatchEvent(e);
  if (e.defaultPrevented) return;
  if (/^(#?\/?(\?.*)?)$/.test(location.hash) || document.querySelector('.login')) leave();
  else if (history.state?.from) history.back();
  else location.hash = '#/';
}

// Holding OK is the long press of a phone. An ordinary press counts when you let
// go, on things that have a menu.
let held = null;
function ok(e) {
  const el = here();
  if (e.repeat) { e.preventDefault(); return; }
  if (el.matches('select')) { e.preventDefault(); choose(el); return; }
  if (el.matches('input[type=checkbox], input[type=radio]')) { e.preventDefault(); el.click(); return; }
  if (el.matches(typed)) {
    if (el !== document.activeElement) { e.preventDefault(); el.focus(); return; }
    // The keyboard was closed with Back: OK opens it again, once the TV has seen that
    // the focus was gone.
    if (keyboard === false && Date.now() - keyboardAt > 300) { e.preventDefault(); stand(el); setTimeout(() => { if (here() === el) el.focus(); }, 200); return; }
    if (el.matches('textarea')) return;
    // Enter on the keyboard of the TV, which sends no form by itself.
    e.preventDefault();
    if (el.form) el.form.querySelector('button:not([type=button])')?.click(); else stand(el);
    return;
  }
  if (!el.closest('.pressable')) return;
  e.preventDefault();
  held = { el, timer: setTimeout(() => {
    held = null;
    el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
  }, 600) };
}

function onKey(e) {
  if (remoteKey(e) === 'Back') { e.preventDefault(); if (!e.repeat) back(); return; }
  if (e.defaultPrevented || e.isComposing) return;
  const el = here();
  if (e.key === 'Enter') { ok(e); return; }
  if (!/^Arrow/.test(e.key)) return;
  const sideways = e.key === 'ArrowLeft' || e.key === 'ArrowRight';
  if (sideways) {
    if (el.matches('input[type=range]')) return; // changes it
    if (el === document.activeElement && el.matches(typed) && el.value) {
      const at = el.selectionStart, end = e.key === 'ArrowLeft' ? 0 : el.value.length;
      if (at === null || at !== end || el.selectionEnd !== at) return; // moves in the text
    }
  }
  e.preventDefault();
  move(e.key);
}

export function startArrows() {
  if (!onTV) return;
  if (!window.seerCast) addEventListener('keydown', onKey); // web/tv calls move itself
  addEventListener('keyup', (e) => {
    if (e.key !== 'Enter' || !held) return;
    const { el, timer } = held;
    held = null;
    clearTimeout(timer);
    if (el.isConnected) el.click();
  });
  document.addEventListener('keyboardStateChange', (e) => { keyboard = !!e.detail?.visibility; keyboardAt = Date.now(); });
  document.addEventListener('focusin', () => {
    const el = here(), b = box(el);
    if (el.matches('.player-buttons button, .player-top button')) button = el;
    // Home comes in the place of signing in, and begins at its first title.
    last = el.closest('.login') ? null : { page: location.hash, name: nameOf(el), at: { x: b.left, y: b.top } };
    if (last && !isSide(el) && layer() === document.body) { arriving = false; left.set(location.hash, last.name); }
  });
  // The pointer of the Magic Remote and the arrows are one: what you point at
  // is where the arrows go on.
  document.addEventListener('mouseover', (e) => {
    const el = e.target.closest?.(things);
    if (el && el !== document.activeElement && !el.matches(typed) && !el.matches('.player *') && layer().contains(el) && !document.activeElement?.matches(typed)) el.focus({ preventScroll: true });
  });
  document.addEventListener('mousedown', (e) => {
    if (e.target.matches?.('select')) { e.preventDefault(); choose(e.target); }
  });
  addEventListener('hashchange', () => {
    since = Date.now();
    arrive();
  });
  // Also the page you are on.
  document.addEventListener('click', (e) => { if (e.target.closest('.side a')?.getAttribute('href') === (location.hash || '#/')) arrive(); });
  new MutationObserver(look).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['inert', 'disabled'] });
  look();
}
