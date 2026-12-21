// Modal questions and short notices. Use ask() instead of confirm() and
// toast() instead of alert(); <Overlays /> in main.jsx draws them.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { Icon } from './icons.jsx';

let show = () => {};
let notify = () => {};

// ask resolves to the value of the chosen option, or null when dismissed.
export const ask = ({ title, text, options }) => new Promise((resolve) => show({ title, text, options, resolve }));
export const toast = (text, bad = false) => notify({ text, bad, id: Math.random() });

export function Modal({ onClose, label, class: cls = '', children }) {
  const ref = useRef();
  // Before the next key press, so nothing typed after Ctrl+K is lost.
  useLayoutEffect(() => {
    const el = ref.current;
    const before = document.activeElement;
    el.showModal();
    return () => { el.close(); before?.focus?.(); };
  }, []);
  return (
    <dialog ref={ref} class={cls} aria-label={label} onCancel={(e) => { e.preventDefault(); onClose(); }}
      onMouseDown={(e) => { if (e.target === ref.current) onClose(); }}>
      {children}
    </dialog>
  );
}

export function Overlays() {
  const [q, setQ] = useState(null);
  const [notes, setNotes] = useState([]);
  useEffect(() => {
    show = setQ;
    notify = (n) => {
      setNotes((l) => [...l, n]);
      setTimeout(() => setNotes((l) => l.filter((x) => x.id !== n.id)), n.bad ? 9000 : 4000);
    };
  }, []);
  const done = (v) => { q.resolve(v); setQ(null); };
  return (
    <>
      {q && (
        <Modal key={q.title} label={q.title} class="ask" onClose={() => done(null)}>
          <h2>{q.title}</h2>
          {q.text && <p>{q.text}</p>}
          <div class="actions">
            {q.options.map((o) => <button key={o.label} class={o.kind || ''} onClick={() => done(o.value)}>{o.label}</button>)}
            <button class="plain" onClick={() => done(null)}>Cancel</button>
          </div>
        </Modal>
      )}
      <div class="toasts" role="status">
        {notes.map((n) => (
          <div key={n.id} class={`toast ${n.bad ? 'bad' : ''}`}><Icon name={n.bad ? 'warn' : 'check'} /><span>{n.text}</span></div>
        ))}
      </div>
    </>
  );
}
