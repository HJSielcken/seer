// Modal questions and short notices. Use ask() instead of confirm() and
// toast() instead of alert(); <Overlays /> in main.jsx draws them.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { Switch } from './components.jsx';
import { Icon } from './icons.jsx';
import { strings } from './strings.js';

let show = () => {};
let notify = () => {};

// ask puts the first option at the far right, where the main button always is.
// kind: primary, or delete for what can't be undone. It resolves to the value of the
// chosen option, or null when dismissed. list is what is under the text, as points.
// With toggle, {label, hint}, there is a switch that starts off, and one option: it
// resolves to whether the switch is on.
export const ask = ({ title, text, list, toggle, options }) => new Promise((resolve) => show({ title, text, list, toggle, options, resolve }));
export const toast = (text, bad = false) => notify({ text, bad, id: Math.random() });

// Modal is every dialog. With a title it gets the same head everywhere: the
// title, what it is about, and a button to close it, with tools beside that.
// busy keeps it open. With onBack it shows a part of what was there, and Escape
// goes back too.
export function Modal({ onClose, title, about, label = title, tools, busy, onBack, class: cls = '', children }) {
  const ref = useRef();
  const close = () => { if (!busy) onClose(); };
  // Before the next key press, so nothing typed after Ctrl+K is lost.
  useLayoutEffect(() => {
    const el = ref.current;
    const before = document.activeElement;
    el.showModal();
    return () => { el.close(); before?.focus?.(); };
  }, []);
  const x = <button type="button" class="icon plain" aria-label="Close" disabled={busy} onClick={close}><Icon name="x" /></button>;
  return (
    <dialog ref={ref} class={cls} aria-label={label} onCancel={(e) => { e.preventDefault(); if (onBack) onBack(); else close(); }}
      onMouseDown={(e) => { if (e.target === ref.current) close(); }}>
      {title && (
        <div class={`picker-head ${onBack ? 'back' : ''}`}>
          {onBack && <button type="button" class="icon plain" aria-label={strings.common.back} title={strings.common.back} onClick={onBack}><Icon name="left" size={22} /></button>}
          <div><h2>{title}</h2>{about && <span class="muted small wrap">{about}</span>}</div>
          {tools ? <div class="picker-tools">{tools}{x}</div> : x}
        </div>
      )}
      {children}
    </dialog>
  );
}

export function Overlays() {
  const [q, setQ] = useState(null);
  const [on, setOn] = useState(false); // the switch of a question
  const [notes, setNotes] = useState([]);
  useEffect(() => {
    show = (next) => { setOn(false); setQ(next); };
    notify = (n) => {
      setNotes((l) => [...l, n]);
      setTimeout(() => setNotes((l) => l.filter((x) => x.id !== n.id)), n.bad ? 9000 : 4000);
    };
  }, []);
  const done = (v) => { q.resolve(v); setQ(null); };
  return (
    <>
      {q && (
        <Modal key={q.title} title={q.title} class="ask" onClose={() => done(null)}>
          {q.text && <p>{q.text}</p>}
          {q.list && <ul>{q.list.map((x) => <li key={x}>{x}</li>)}</ul>}
          {q.toggle && <Switch {...q.toggle} checked={on} onChange={setOn} />}
          <div class="actions">
            <button class="plain" onClick={() => done(null)}>Cancel</button>
            {[...q.options].reverse().map((o) => <button key={o.label} class={o.kind || ''} onClick={() => done(q.toggle ? on : o.value)}>{o.label}</button>)}
          </div>
        </Modal>
      )}
      <div class="toasts" role="status">
        {notes.map((n) => (
          <div key={n.id} class={`toast ${n.bad ? 'bad' : ''}`}>
            <Icon name={n.bad ? 'warn' : 'check'} /><span class="grow">{n.text}</span>
            <button type="button" class="icon plain" aria-label={strings.common.close} title={strings.common.close} onClick={() => setNotes((l) => l.filter((x) => x.id !== n.id))}><Icon name="x" /></button>
          </div>
        ))}
      </div>
    </>
  );
}
