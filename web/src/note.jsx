// Short texts people write to each other: answers, reports and reasons.
import { render } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import { Modal } from './dialog.jsx';
import { Icon } from './icons.jsx';

export function NoteField({ label, value, onInput, placeholder, focus }) {
  const ref = useRef();
  useEffect(() => { if (focus) ref.current.focus(); }, []);
  return (
    <label class="field note-field"><span class="field-label">{label}</span>
      <textarea ref={ref} rows={3} maxlength={1000} value={value} placeholder={placeholder} onInput={(e) => onInput(e.currentTarget.value)} /></label>
  );
}

// Note is a dialog around a form, with its buttons in the foot.
export function Note({ title, about, onClose, busy, foot, children }) {
  return (
    <Modal label={title} class="picker note-box" onClose={() => { if (!busy) onClose(); }}>
      <div class="picker-head">
        <div><h2>{title}</h2>{about && <span class="muted small wrap">{about}</span>}</div>
        <button class="icon plain" aria-label="Close" disabled={busy} onClick={onClose}><Icon name="x" /></button>
      </div>
      <div class="picker-list">{children}</div>
      <div class="manage-foot"><div class="actions">{foot}</div></div>
    </Modal>
  );
}

function Decline({ request: r, done }) {
  const [reason, setReason] = useState('');
  const m = r.media;
  return (
    <Note title={`Decline ${m?.title || 'this request'}?`} about={`Requested by ${r.requestedBy || 'someone unknown'}`} onClose={() => done(null)}
      foot={<><button onClick={() => done(null)}>Cancel</button><button class="delete" onClick={() => done({ reason })}>Decline</button></>}>
      <NoteField focus label={<>Reason <span class="muted">(optional)</span></>} value={reason} onInput={setReason} placeholder={`${r.requestedBy || 'They'} will see this.`} />
    </Note>
  );
}

// askReason asks why a request is declined. It resolves to what to send along,
// or null when it isn't declined after all.
export const askReason = (request) => new Promise((resolve) => {
  const box = document.body.appendChild(document.createElement('div'));
  const done = (v) => { render(null, box); box.remove(); resolve(v); };
  render(<Decline request={request} done={done} />, box);
});
