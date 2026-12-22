// The collection a movie belongs to: what you have, what is missing, and
// following it.
import { useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch } from './hooks.js';
import { Error, HitCard, Thumb } from './components.jsx';
import { ask, Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { day, plural, today } from './format.js';

const isOut = (p) => !!p.releaseDate && p.releaseDate <= today();
const canAsk = (p) => !p.requested && (!p.status || p.status === 'unmonitored');

function RequestMissing({ parts, name, onClose, reload }) {
  const [picked, setPicked] = useState(parts.filter(isOut).map((p) => p.tmdbId));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const toggle = (id) => setPicked(picked.includes(id) ? picked.filter((x) => x !== id) : [...picked, id]);
  const request = async () => {
    setBusy(true); setErr(null);
    const left = parts.filter((p) => picked.includes(p.tmdbId));
    const n = left.length;
    try {
      // One by one: each is a normal request, and the weekly limit can stop it halfway.
      while (left.length) {
        await api.post('/requests', { type: 'movie', tmdbId: left[0].tmdbId, seasons: [] });
        left.shift();
      }
      toast(`${plural(n, 'movie')} requested. ${can('auto_approve') ? 'seer is searching.' : 'An admin will approve it soon.'}`);
      onClose();
    } catch (e) {
      const done = n - left.length;
      if (done) toast(`${done} of ${plural(n, 'movie')} requested.`);
      setPicked(left.map((p) => p.tmdbId));
      setErr(e); setBusy(false);
    }
    reload();
  };
  return (
    <Modal label={`Request movies of ${name}`} class="picker" onClose={() => { if (!busy) onClose(); }}>
      <div class="picker-head">
        <div><h2>Request missing movies</h2><span class="muted small wrap">{name}</span></div>
        <button class="icon plain" aria-label="Close" disabled={busy} onClick={onClose}><Icon name="x" /></button>
      </div>
      <Error error={err} />
      <div class="picker-list">
        {parts.map((p) => (
          <label class="manage-file" key={p.tmdbId}>
            <input type="checkbox" checked={picked.includes(p.tmdbId)} onChange={() => toggle(p.tmdbId)} />
            <Thumb path={p.posterPath} />
            <span class="grow"><strong class="wrap">{p.title}</strong><span class="muted small">{!p.releaseDate ? 'No date yet' : isOut(p) ? p.year : `Out on ${day(p.releaseDate)}`}</span></span>
          </label>
        ))}
      </div>
      <div class="manage-foot">
        <strong>{picked.length ? plural(picked.length, 'movie') : 'Nothing chosen'}</strong>
        <div class="actions"><button class="primary" disabled={busy || !picked.length} onClick={request}>{busy ? 'Working…' : 'Request'}</button></div>
      </div>
    </Modal>
  );
}

export function Collection({ movieId }) {
  const { data: c, reload } = useFetch(`/collections/of/${movieId}`, 60000);
  const [requesting, setRequesting] = useState(false);
  if (!c) return null; // most movies have none, so it doesn't hold a place while loading
  const have = c.parts.filter((p) => p.status === 'available').length;
  const missing = c.parts.filter(canAsk);
  const follow = async () => {
    try {
      if (c.followedBy) {
        if (!await ask({ title: `Stop following ${c.name}?`, text: 'New movies are no longer added. What is in your library stays.', options: [{ label: 'Stop following', value: true, kind: 'primary' }] })) return;
        await api.del(`/collections/${c.id}/follow`);
        toast(`You no longer follow ${c.name}.`);
      } else {
        if (!await ask({ title: `Follow ${c.name}?`, text: 'seer adds the movies that aren\'t out yet, and new ones when they are announced. You request the others yourself.', options: [{ label: 'Follow', value: true, kind: 'primary' }] })) return;
        const r = await api.put(`/collections/${c.id}/follow`, {});
        toast(r.added ? `Following. ${plural(r.added, 'movie')} added.` : 'Following. New movies are added when they are announced.');
      }
      reload();
    } catch (e) { toast(e.message, true); }
  };
  return (
    <div class="collection">
      <div class="section-head">
        <div><h2>{c.name}</h2><p class="muted">You have {have} of {plural(c.parts.length, 'movie')}.{c.followedBy ? ` Followed by ${c.followedBy}: new ones are added.` : ''}</p></div>
        <div class="actions">
          {can('request') && missing.length > 0 && <button class="solid" onClick={() => setRequesting(true)}><Icon name="plus" size={16} />Request missing</button>}
          {can('manage_library') && <button aria-pressed={!!c.followedBy} onClick={follow}>{c.followedBy ? 'Stop following' : 'Follow'}</button>}
        </div>
      </div>
      <div class="scroller">{c.parts.map((p) => <HitCard key={p.tmdbId} r={p.requested && p.status === 'unmonitored' ? { ...p, status: 'wanted' } : p} />)}</div>
      {requesting && <RequestMissing parts={missing} name={c.name} onClose={() => setRequesting(false)} reload={reload} />}
    </div>
  );
}
