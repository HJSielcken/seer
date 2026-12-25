// On a TV a <select> opens as a dialog with its options.
import { useEffect, useState } from 'preact/hooks';
import { setChoose } from './arrows.js';
import { Choice } from './choice.jsx';
import { Modal } from './dialog.jsx';
import { strings } from './strings.js';

export function SelectPicker() {
  const [el, setEl] = useState(null);
  useEffect(() => { setChoose(setEl); return () => setChoose(() => {}); }, []);
  if (!el) return null;
  const pick = (value) => {
    setEl(null);
    if (value === el.value) return;
    el.value = value;
    el.dispatchEvent(new Event('change', { bubbles: true }));
  };
  const title = el.getAttribute('aria-label') || el.closest('label')?.querySelector('.field-label')?.textContent || strings.play.choose;
  return (
    <Modal title={title} class="ask" onClose={() => setEl(null)}>
      <Choice label={title} value={el.value} onPick={pick} options={[...el.options].filter((o) => !o.disabled).map((o) => [o.value, o.text])} />
    </Modal>
  );
}
