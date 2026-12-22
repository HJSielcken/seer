// Menu is the ⋯ button with everything you don't need all the time: a popup
// under the button, or a sheet from the bottom on a phone.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { Modal } from './dialog.jsx';
import { usePhone } from './hooks.js';
import { Icon } from './icons.jsx';

// items: {label, icon?, hint?, danger?, disabled?, run} or {label, href}.
// Falsy items are left out; without any there is no button.
export function Menu({ label, items, small }) {
  const list = items.filter(Boolean);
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
    if (e.key === 'Escape' && !phone) { e.preventDefault(); close(); return; }
    if (e.key === 'Tab' && !phone) { setOpen(false); return; }
    const all = [...popup.current.querySelectorAll('[role=menuitem]:not(:disabled)')];
    const i = all.indexOf(document.activeElement);
    const to = { ArrowDown: (i + 1) % all.length, ArrowUp: (i - 1 + all.length) % all.length, Home: 0, End: all.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    all[to]?.focus();
  };

  if (!list.length) return null;
  const body = (
    <div ref={popup} class={`menu-items ${up && !phone ? 'up' : ''}`} role="menu" aria-label={label} onKeyDown={onKey}>
      {list.map((it) => {
        const inside = <>{it.icon && <Icon name={it.icon} />}<span class="grow">{it.label}{it.hint && <span class="muted small">{it.hint}</span>}</span></>;
        return it.href
          ? <a key={it.label} role="menuitem" href={it.href} onClick={() => pick(it)}>{inside}</a>
          : <button key={it.label} type="button" role="menuitem" class={it.danger ? 'danger' : ''} disabled={it.disabled} onClick={() => pick(it)}>{inside}</button>;
      })}
    </div>
  );
  return (
    <div class="menu" ref={root}>
      <button ref={button} type="button" class={`icon ${small ? 'plain' : ''}`} aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open}
        onClick={() => setOpen(!open)}><Icon name="more" size={20} /></button>
      {open && (phone ? (
        <Modal label={label} class="menu-sheet" onClose={close}>
          <div class="picker-head"><h2>{label}</h2><button class="icon plain" aria-label="Close" onClick={close}><Icon name="x" /></button></div>
          {body}
        </Modal>
      ) : body)}
    </div>
  );
}
