// Titles to upgrade: which titles in the library seer may replace the files of
// when it finds a better version. It is a part of Settings, saved by itself.
import { useState } from 'preact/hooks';
import { api } from './api.js';
import { Error, Spinner, Thumb } from './components.jsx';
import { Modal, toast } from './dialog.jsx';
import { useFetch } from './hooks.js';
import { upgradeLine } from './format.js';
import { fill, strings } from './strings.js';

const w = strings.upgrades;

export function Upgrades() {
  const { data } = useFetch('/upgrades');
  const [open, setOpen] = useState(false);
  return (
    <div class="field">
      <span class="field-label">{w.title}</span>
      <div><button type="button" onClick={() => setOpen(true)}>{w.choose}</button></div>
      {data && <small class="muted">{data.length ? fill(w.count, { on: data.filter((u) => u.on).length, all: data.length }) : w.nothing}</small>}
      {open && <Choose onClose={() => setOpen(false)} />}
    </div>
  );
}

function Choose({ onClose }) {
  const { data, error } = useFetch('/upgrades', 0, { fresh: true });
  const [picked, setPicked] = useState(null); // ids; null until something is changed
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const list = data || [];
  const ids = picked ?? list.filter((u) => u.on).map((u) => u.id);
  const has = (u) => ids.includes(u.id);
  const toggle = (some) => setPicked(some.every(has) ? ids.filter((id) => !some.some((u) => u.id === id)) : [...new Set([...ids, ...some.map((u) => u.id)])]);
  const on = list.filter((u) => has(u) && !u.on).map((u) => u.id);
  const off = list.filter((u) => !has(u) && u.on).map((u) => u.id);
  const save = async () => {
    setBusy(true); setErr(null);
    try { await api.put('/upgrades', { on, off }); toast(w.saved); onClose(); } catch (e) { setErr(e); setBusy(false); }
  };
  const part = (type, label) => {
    const some = list.filter((u) => u.type === type);
    const n = some.filter(has).length;
    return some.length > 0 && (
      <div key={type}>
        <label class="manage-file upgrade-head">
          <input type="checkbox" checked={n === some.length} indeterminate={n > 0 && n < some.length} onChange={() => toggle(some)} />
          <strong class="grow">{label}</strong><span class="muted small">{fill(w.count, { on: n, all: some.length })}</span>
        </label>
        {some.map((u) => (
          <label class="manage-file" key={u.id}>
            <input type="checkbox" checked={has(u)} onChange={() => toggle([u])} />
            <Thumb path={u.posterPath} />
            <span class="grow"><span><b>{u.title}</b> <span class="muted">{u.year || ''}</span></span><span class="muted small">{upgradeLine(u)}</span></span>
          </label>
        ))}
      </div>
    );
  };
  return (
    <Modal title={w.title} about={w.about} class="picker" busy={busy} onClose={onClose}>
      <Error error={error || err} />
      <div class="picker-list">
        {!data && !error && <Spinner />}
        {part('movie', strings.types.movies)}
        {part('tv', strings.types.series)}
        {data && <p class="muted small">{list.length ? w.listed : w.nothing}</p>}
      </div>
      {list.length > 0 && (
        <div class="manage-foot">
          <strong>{fill(w.count, { on: ids.length, all: list.length })}</strong>
          <div class="actions"><button type="button" class="primary" disabled={busy || !(on.length + off.length)} onClick={save}>{busy ? strings.common.saving : strings.common.save}</button></div>
        </div>
      )}
    </Modal>
  );
}
