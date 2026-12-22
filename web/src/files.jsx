// Manage files: choose files of a title, and move them to another or delete
// them from disk.
import { useState } from 'preact/hooks';
import { api, bytes } from './api.js';
import { clearCache, useFetch } from './hooks.js';
import { Error, Spinner } from './components.jsx';
import { Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { epCode, plural } from './format.js';
import { MoveTo } from './move.jsx';

const fileName = (path) => path.split('/').pop();
const total = (files) => files.reduce((n, f) => n + f.size + f.extras.reduce((x, e) => x + e.size, 0), 0);
const seasonOf = (f) => f.episodes[0]?.season ?? 0;
const seasonName = (n) => (n === 0 ? 'Specials' : `Season ${n}`);

export function ManageFiles({ media, episodes, downloads, onClose, reload }) {
  const { data, error } = useFetch(`/media/${media.id}/files`, 0, { fresh: true });
  const [picked, setPicked] = useState(null); // ids; null until something is chosen
  const [open, setOpen] = useState({});
  const [confirming, setConfirming] = useState(false);
  const [moving, setMoving] = useState(false);
  const [stop, setStop] = useState([]); // seasons to stop looking for
  const [removeTitle, setRemoveTitle] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);

  const files = data?.files || [];
  const isMovie = media.type === 'movie';
  // A movie with one file leaves nothing to choose.
  const ids = picked ?? (isMovie && files.length === 1 ? [files[0].id] : []);
  const has = (f) => ids.includes(f.id);
  const chosen = files.filter(has);
  const toggle = (list) => setPicked(list.every(has) ? ids.filter((id) => !list.some((f) => f.id === id)) : [...new Set([...ids, ...list.map((f) => f.id)])]);
  const titles = new Map(episodes.map((e) => [`${e.season}/${e.episode}`, e.title]));
  const label = (f) => (isMovie || !f.episodes.length ? fileName(f.path)
    : `${f.episodes.map((e) => e.episode).join(' and ')}. ${titles.get(`${f.episodes[0].season}/${f.episodes[0].episode}`) || fileName(f.path)}`);

  const seasons = [...new Set(files.map(seasonOf))].sort((a, b) => (a === 0) - (b === 0) || a - b);
  const everything = files.length > 0 && chosen.length === files.length && !data.unknown.length;
  // Torrents hold the same data. The server decides by the same rule.
  const touched = (data?.torrents || []).filter((t) => t.fileIds.some((id) => ids.includes(id)));
  const goes = (t) => !t.shared && t.fileIds.every((id) => ids.includes(id));
  // Seasons that lose all their files, while seer still looks for other episodes.
  const rest = isMovie ? [] : seasons.filter((sn) => files.filter((f) => seasonOf(f) === sn).every(has))
    .map((sn) => ({ sn, n: episodes.filter((e) => e.season === sn && e.monitored && !e.hasFile).length })).filter((x) => x.n);
  const dropping = everything && removeTitle;

  const remove = async () => {
    setBusy(true); setErr(null);
    try {
      const r = await api.post(`/media/${media.id}/files/delete`, { files: ids, stopSeasons: dropping ? [] : stop.filter((sn) => rest.some((x) => x.sn === sn)), removeTitle: dropping });
      if (r.problems.length) toast(r.problems.join(' '), true);
      if (r.deleted) toast(`${plural(r.deleted, 'file')} deleted${r.removed ? `, and ${media.title} is no longer in seer` : ''}.`);
      onClose();
      if (r.removed) { clearCache(); location.hash = '#/library'; }
      else reload();
    } catch (e) { setErr(e); setBusy(false); }
  };

  const row = (f) => (
    <label class="manage-file" key={f.id}>
      <input type="checkbox" checked={has(f)} onChange={() => toggle([f])} />
      <span class="grow"><strong class="wrap">{label(f)}</strong>
        {(f.missing || (!isMovie && f.extras.length > 0)) && <span class="muted small">{f.missing ? 'No longer on disk' : `with ${plural(f.extras.length, 'extra file')}`}</span>}</span>
      <span class="manage-size muted small">{f.missing ? '' : bytes(f.size)}</span>
    </label>
  );

  if (moving) {
    const lose = chosen.flatMap((f) => f.episodes.map((e) => `${e.season}/${e.episode}`));
    // Another version of the same movie or episodes stays.
    const kept = new Set(files.filter((f) => !has(f)).flatMap((f) => f.episodes.map((e) => `${e.season}/${e.episode}`)));
    return <MoveTo from={media} files={chosen} keeps={isMovie && chosen.length < files.length} lose={[...new Set(lose)].filter((k) => !kept.has(k))}
      post={`/media/${media.id}/files/move`} onClose={onClose} onDone={() => { onClose(); reload(); }} />;
  }
  return (
    <Modal title={confirming ? `Delete ${plural(chosen.length, 'file')}?` : 'Manage files'} class="picker" busy={busy} onClose={onClose}
      about={confirming ? `${media.title}. This can't be undone.` : `${media.title}. Move or delete files.`}>
      <Error error={error || err} />
      <div class="picker-list" key={confirming ? 'confirm' : 'choose'}>
        {!data && !error && <Spinner />}
        {data && !files.length && <p>seer doesn't know where the files of this title are, so it can't delete them.</p>}

        {!confirming && isMovie && files.map(row)}
        {!confirming && !isMovie && files.length > 0 && (
          <label class="manage-file">
            <input type="checkbox" checked={chosen.length === files.length} indeterminate={chosen.length > 0 && chosen.length < files.length} onChange={() => toggle(files)} />
            <strong class="grow">The whole series</strong><span class="manage-size muted small">{bytes(total(files))}</span>
          </label>
        )}
        {!confirming && !isMovie && seasons.map((sn) => {
          const list = files.filter((f) => seasonOf(f) === sn);
          const n = list.filter(has).length;
          const isOpen = open[sn] ?? seasons.length === 1;
          return (
            <div key={sn}>
              <div class="manage-season">
                <input type="checkbox" aria-label={`All of ${seasonName(sn)}`} checked={n === list.length} indeterminate={n > 0 && n < list.length} onChange={() => toggle(list)} />
                <button aria-expanded={isOpen} onClick={() => setOpen({ ...open, [sn]: !isOpen })}>
                  <strong>{seasonName(sn)}</strong><span class="muted small">{n ? `${n} of ${plural(list.length, 'file')} chosen` : plural(list.length, 'file')}</span>
                  <span class="manage-size muted small">{bytes(total(list))}</span><Icon name={isOpen ? 'open' : 'right'} />
                </button>
              </div>
              {isOpen && <div class="manage-episodes">{list.map(row)}</div>}
            </div>
          );
        })}
        {!confirming && files.length > 0 && data.unknown.length > 0 && (
          <p class="muted small">seer doesn't know where the files of {plural(data.unknown.length, 'more episode')} are, so you can't delete them here: {data.unknown.slice(0, 6).map((e) => epCode(e.season, e.episode)).join(', ')}{data.unknown.length > 6 ? ' and more' : ''}.</p>
        )}

        {confirming && (
          <>
            {!dropping && <p>seer won't download {isMovie ? 'this movie' : 'these episodes'} again, unless you turn on auto-download for {isMovie ? 'it' : 'them'}.</p>}
            {touched.filter(goes).map((t) => <p key={t.name}>The torrent <span class="wrap">{t.name}</span> is removed from qBittorrent too, because it holds the same data.</p>)}
            {touched.filter((t) => !goes(t)).map((t) => <p key={t.name} class="warn"><Icon name="warn" size={18} /><span>The torrent <span class="wrap">{t.name}</span> stays in qBittorrent, because it {t.shared ? 'may hold' : 'holds'} other files too. The disk space is only freed when you remove that torrent.</span></p>)}
            {data.torrentError && <p class="warn"><Icon name="warn" size={18} /><span>qBittorrent can't be reached. Torrents with these files stay there and keep using the disk space.</span></p>}
            {everything && (
              <label class="manage-option">
                <input type="checkbox" checked={removeTitle} onChange={() => setRemoveTitle(!removeTitle)} />
                <span>Also remove {media.title} from seer{downloads > 0 ? `, and cancel ${plural(downloads, 'download')}` : ''}</span>
              </label>
            )}
            {!dropping && rest.map(({ sn, n }) => (
              <label class="manage-option" key={sn}>
                <input type="checkbox" checked={stop.includes(sn)} onChange={() => setStop(stop.includes(sn) ? stop.filter((x) => x !== sn) : [...stop, sn])} />
                <span>Also stop looking for the other {plural(n, 'episode')} of {seasonName(sn).toLowerCase()}</span>
              </label>
            ))}
            <ul class="doomed">
              {chosen.flatMap((f) => [{ path: f.path, size: f.size, missing: f.missing }, ...f.extras]).map((x) => (
                <li key={x.path}><span title={x.path}>{fileName(x.path)}</span><span class="manage-size muted small">{x.missing ? 'No longer on disk' : bytes(x.size)}</span></li>
              ))}
            </ul>
          </>
        )}
      </div>
      {files.length > 0 && (
        <div class="manage-foot">
          <strong>{chosen.length ? `${plural(chosen.length, 'file')}, ${bytes(total(chosen)) || '0 B'}` : 'Nothing chosen'}</strong>
          <div class="actions">
            {confirming
              ? <><button disabled={busy} onClick={() => { setConfirming(false); setErr(null); }}>Back</button><button class="delete" disabled={busy} onClick={remove}>{busy ? 'Deleting…' : `Delete ${plural(chosen.length, 'file')}`}</button></>
              : <><button class="danger" disabled={!chosen.length} onClick={() => setConfirming(true)}><Icon name="trash" size={16} />Delete…</button>
                <button disabled={!chosen.length || chosen.some((f) => f.missing)} onClick={() => setMoving(true)}><Icon name="out" size={16} />Move…</button></>}
          </div>
        </div>
      )}
    </Modal>
  );
}
