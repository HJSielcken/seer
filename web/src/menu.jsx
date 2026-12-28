// Menu is the ⋯ button with everything you don't need all the time: a popup
// under the button, or a sheet from the bottom on a phone.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { Modal } from './dialog.jsx';
import { usePhone } from './hooks.js';
import { Icon } from './icons.jsx';
import { onTV } from './webos.js';

// onKeys moves between the rows of a menu with the arrow keys, Home and End.
function onKeys(e) {
  const all = [...e.currentTarget.querySelectorAll('[role=menuitem]:not(:disabled)')];
  const i = all.indexOf(document.activeElement);
  const to = { ArrowDown: (i + 1) % all.length, ArrowUp: (i - 1 + all.length) % all.length, Home: 0, End: all.length - 1 }[e.key];
  if (to === undefined) return;
  e.preventDefault();
  all[to]?.focus();
}

// A TV has nowhere to open another site.
const usable = (items) => items.filter((it) => it && !(onTV && it.href && !it.href.startsWith('#')));

const Rows = ({ items, onPick }) => items.map((it) => {
  const inside = <>{it.icon && <Icon name={it.icon} />}<span class="grow">{it.label}{it.hint && <span class="muted small">{it.hint}</span>}</span></>;
  return it.href
    ? <a key={it.label} role="menuitem" href={it.href} onClick={() => onPick(it)}>{inside}</a>
    : <button key={it.label} type="button" role="menuitem" class={it.danger ? 'danger' : ''} disabled={it.disabled} onClick={() => onPick(it)}>{inside}</button>;
});

// items: {label, icon?, hint?, danger?, disabled?, run} or {label, href}.
// Falsy items are left out; without any there is no button. icon is what the
// button shows, with its label as name.
export function Menu({ label, text, items, small, icon = 'more', disabled }) {
  const list = usable(items);
  const phone = usePhone();
  const [open, setOpen] = useState(false);
  const [up, setUp] = useState(false);
  const root = useRef();
  const button = useRef();
  const popup = useRef();

  const close = () => { setOpen(false); button.current?.focus(); };
  const pick = (it) => {
    close();
    // The next frame, so a dialog it opens comes after this one is gone.
    if (it.run) requestAnimationFrame(it.run);
  };
  useEffect(() => {
    if (!open || phone) return;
    const outside = (e) => { if (!root.current?.contains(e.target)) setOpen(false); };
    document.addEventListener('pointerdown', outside);
    return () => document.removeEventListener('pointerdown', outside);
  }, [open, phone]);
  useLayoutEffect(() => {
    if (!open || phone) return;
    const at = button.current.getBoundingClientRect();
    const height = popup.current.offsetHeight;
    setUp(at.bottom + height + 12 > innerHeight && at.top > height + 12);
    popup.current.querySelector('[role=menuitem]:not(:disabled)')?.focus({ preventScroll: true });
  }, [open, phone]);

  const onKey = (e) => {
    if (e.key === 'Escape' && !phone) { e.preventDefault(); e.stopPropagation(); close(); return; }
    if (e.key === 'Tab' && !phone) { setOpen(false); return; }
    onKeys(e);
  };

  if (!list.length) return null;
  const body = (
    <div ref={popup} class={`menu-items ${up && !phone ? 'up' : ''}`} role="menu" aria-label={label} onKeyDown={onKey}>
      <Rows items={list} onPick={pick} />
    </div>
  );
  return (
    <div class="menu" ref={root}>
      <button ref={button} type="button" class={`icon ${small ? 'plain' : ''}`} aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} disabled={disabled}
        onClick={() => setOpen(!open)}><Icon name={icon} size={20} />{text && <span>{text}</span>}</button>
      {open && (phone ? (
        <Modal title={label} class="menu-sheet" onClose={close}>
          {body}
        </Modal>
      ) : body)}
    </div>
  );
}

// ItemMenu is the menu of something in a list, which a right click or a long
// press opens (see press.js): at the pointer, or a sheet on a phone. head is
// above the rows, with tools ({label, icon, run}) beside it.
export function ItemMenu({ label, at, head, tools = [], items, onClose }) {
  const list = usable(items);
  const phone = usePhone();
  const popup = useRef();
  const [place, setPlace] = useState({ left: at.x, top: at.y });
  const pick = (it) => { onClose(); if (it.run) requestAnimationFrame(it.run); };
  useEffect(() => {
    if (phone) return;
    const outside = (e) => { if (!popup.current?.contains(e.target)) onClose(); };
    const key = (e) => { if (e.key === 'Escape') { e.preventDefault(); onClose(); } };
    document.addEventListener('pointerdown', outside);
    document.addEventListener('keydown', key);
    addEventListener('scroll', onClose, { passive: true });
    return () => { document.removeEventListener('pointerdown', outside); document.removeEventListener('keydown', key); removeEventListener('scroll', onClose); };
  }, [phone]);
  // It stays on the screen, also when a row is added.
  useLayoutEffect(() => {
    if (phone) return;
    const { offsetWidth: w, offsetHeight: h } = popup.current;
    setPlace({ left: Math.max(8, Math.min(at.x, innerWidth - w - 8)), top: Math.max(8, Math.min(at.y, innerHeight - h - 8)) });
  }, [phone, list.length, at.x, at.y]);
  // At the first row, also when that comes a moment later than the others.
  const moved = useRef(false);
  useEffect(() => { if (!phone && !moved.current) popup.current.querySelector('[role=menuitem]:not(:disabled)')?.focus({ preventScroll: true }); }, [phone, list.length]);
  const top = (
    <div class="menu-head">
      {head}
      {tools.filter(Boolean).map((t) => <button key={t.label} type="button" class="icon plain" aria-label={t.label} title={t.label} onClick={() => pick(t)}><Icon name={t.icon} size={20} /></button>)}
      {phone && <button type="button" autofocus class="icon plain" aria-label="Close" onClick={onClose}><Icon name="x" /></button>}
    </div>
  );
  const body = <div class="menu-items" role="menu" aria-label={label} onKeyDown={onKeys}><Rows items={list} onPick={pick} /></div>;
  return phone
    ? <Modal label={label} class="menu-sheet" onClose={onClose}>{top}{body}</Modal>
    : <div ref={popup} class="item-menu" onKeyDown={() => { moved.current = true; }} style={{ left: `${place.left}px`, top: `${place.top}px` }}>{top}{body}</div>;
}
