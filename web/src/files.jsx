// Manage files: choose files of a title, and move them to another or delete
// them from disk. The button at the end of a file shows what is in it.
import { useState } from 'preact/hooks';
import { api, bytes } from './api.js';
import { clearCache, useFetch } from './hooks.js';
import { Error, Spinner } from './components.jsx';
import { Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { epCode, fileTitle, plural } from './format.js';
import { FileDetails } from './file-details.jsx';
import { MoveTo } from './move.jsx';
import { fill, strings } from './strings.js';

const w = strings.files;

const fileName = (path) => path.split('/').pop();
const total = (files) => files.reduce((n, f) => n + f.size + f.extras.reduce((x, e) => x + e.size, 0), 0);
const seasonOf = (f) => f.episodes[0]?.season ?? 0;
const seasonName = (n) => (n === 0 ? 'Specials' : `Season ${n}`);

// JellyfinFile is the file Jellyfin has for a movie without files in seer: under
// another title, from where onMove brings it here, or out of reach.
export function JellyfinFile({ f, onMove, onClose }) {
  if (!f.mediaId) return <div class="file"><code>{f.path}</code><p class="small">Jellyfin has this file, but seer can't find it there. Check the Jellyfin folder in <a href="#/settings">Settings</a>.</p></div>;
  return (
    <div class="file">
      <code>{f.path}</code>
      <p class="small">{bytes(f.size)}, listed under the other title <a href={`#/media/${f.mediaId}`} onClick={onClose}>{f.title}{f.year ? ` (${f.year})` : ''}</a>.</p>
      <button onClick={onMove}><Icon name="down" size={16} />Move it here…</button>
    </div>
  );
}

// MoveHere asks what to do with the title that such a file is at.
export function MoveHere({ media, f, onClose, onDone }) {
  return <MoveTo here={media} from={{ type: 'movie', tmdbId: f.tmdbId, title: f.title, year: f.year }} files={[{ id: f.id, path: f.path }]} keeps={!f.only}
    post={`/media/${f.mediaId}/files/move`} onClose={onClose} onDone={onDone} />;
}

// MoveFiles asks which title chosen files really are of, and moves them there.
export function MoveFiles({ media, files, chosen, onClose, onDone }) {
  const has = (f) => chosen.some((c) => c.id === f.id);
  const lose = chosen.flatMap((f) => f.episodes.map((e) => `${e.season}/${e.episode}`));
  // Another version of the same movie or episodes stays.
  const kept = new Set(files.filter((f) => !has(f)).flatMap((f) => f.episodes.map((e) => `${e.season}/${e.episode}`)));
  return <MoveTo from={media} files={chosen} keeps={media.type === 'movie' && chosen.length < files.length} lose={[...new Set(lose)].filter((k) => !kept.has(k))}
    post={`/media/${media.id}/files/move`} onClose={onClose} onDone={onDone} />;
}

// ManageFiles has you choose files. With doomed, the ids of files that were
// chosen in the list on the title's page, it only asks whether to delete them.
export function ManageFiles({ media, episodes, downloads, doomed, onClose, reload }) {
  const { data, error } = useFetch(`/media/${media.id}/files`, 0, { fresh: true });
  const [picked, setPicked] = useState(doomed || null); // ids; null until something is chosen
  const [open, setOpen] = useState({});
  const [confirming, setConfirming] = useState(!!doomed);
  const [moving, setMoving] = useState(false);
  const [looking, setLooking] = useState(null); // the file whose details are open
  const [stop, setStop] = useState([]); // seasons to turn auto-download off for
  const [removeTitle, setRemoveTitle] = useState(false);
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
  // Seasons that lose all their files, while auto-download is on for other episodes.
  const rest = isMovie ? [] : seasons.filter((sn) => files.filter((f) => seasonOf(f) === sn).every(has))
    .map((sn) => ({ sn, n: episodes.filter((e) => e.season === sn && e.monitored && !e.hasFile).length })).filter((x) => x.n);
  const dropping = everything && removeTitle;

  const remove = async () => {
    setBusy(true); setErr(null);
    try {
      const r = await api.post(`/media/${media.id}/files/delete`, { files: ids, stopSeasons: dropping ? [] : stop.filter((sn) => rest.some((x) => x.sn === sn)), removeTitle: dropping });
      if (r.problems.length) toast(r.problems.join(' '), true);
      if (r.deleted) toast(fill(r.removed ? w.deletedTitle : w.deleted, { files: plural(r.deleted, 'file'), title: media.title }));
      onClose();
      if (r.removed) { clearCache(); location.hash = '#/library'; }
      else reload();
    } catch (e) { setErr(e); setBusy(false); }
  };

  const row = (f) => (
    <div class="manage-row" key={f.id}>
      <label class="manage-file">
        <input type="checkbox" checked={has(f)} onChange={() => toggle([f])} />
        <span class="grow"><strong class="wrap">{label(f)}</strong>
          {(f.missing || (!isMovie && f.extras.length > 0)) && <span class="muted small">{f.missing ? 'No longer on disk' : `with ${plural(f.extras.length, 'extra file')}`}</span>}</span>
        <span class="manage-size muted small">{f.missing ? '' : bytes(f.size)}</span>
      </label>
      {!f.missing && <button type="button" class="icon plain" aria-label={`Details of ${label(f)}`} title="File details" onClick={() => setLooking(f)}><Icon name="info" size={20} width={1.5} /></button>}
    </div>
  );

  if (moving && data.jellyfin) return <MoveHere media={media} f={data.jellyfin} onClose={onClose} onDone={() => { onClose(); reload(); }} />;
  if (moving) return <MoveFiles media={media} files={files} chosen={chosen} onClose={onClose} onDone={() => { onClose(); reload(); }} />;
  return (
    <Modal title={confirming ? `Delete ${plural(data ? chosen.length : ids.length, 'file')}?` : 'Manage files'} class="picker" busy={busy} onClose={onClose}
      about={confirming ? `${media.title}. This can't be undone.` : media.title}>
      <Error error={error || err} />
      <div class="picker-list" key={confirming ? 'confirm' : 'choose'}>
        {!data && !error && <Spinner />}
        {data?.jellyfin && <JellyfinFile f={data.jellyfin} onClose={onClose} onMove={() => setMoving(true)} />}
        {data && !files.length && !data.jellyfin && <p>seer can't find the files of {media.title}. Delete them in Jellyfin.</p>}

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
          <p class="muted small">Delete these in Jellyfin, seer can't find their files: {data.unknown.slice(0, 6).map((e) => epCode(e.season, e.episode)).join(', ')}{data.unknown.length > 6 ? ` and ${data.unknown.length - 6} more` : ''}.</p>
        )}

        {confirming && data && (
          <>
            {!dropping && <p>Auto-download is turned off for {isMovie ? 'this movie' : 'these episodes'}.</p>}
            {touched.filter(goes).map((t) => <p key={t.name}>Also deletes the torrent <span class="wrap">{t.name}</span>.</p>)}
            {touched.filter((t) => !goes(t)).map((t) => <p key={t.name} class="warn"><Icon name="warn" size={18} /><span>The torrent <span class="wrap">{t.name}</span> {t.shared ? 'may have' : 'has'} other files too, so it stays. No disk space is freed until you delete it.</span></p>)}
            {data.torrentError && <p class="warn"><Icon name="warn" size={18} /><span>Can't reach qBittorrent. Torrents with these files stay and keep using disk space.</span></p>}
            {everything && (
              <label class="manage-option">
                <input type="checkbox" checked={removeTitle} onChange={() => setRemoveTitle(!removeTitle)} />
                <span>{fill(downloads > 0 ? w.alsoRemoveCancel : w.alsoRemove, { title: media.title, downloads: plural(downloads, 'download') })}</span>
              </label>
            )}
            {!dropping && rest.map(({ sn, n }) => (
              <label class="manage-option" key={sn}>
                <input type="checkbox" checked={stop.includes(sn)} onChange={() => setStop(stop.includes(sn) ? stop.filter((x) => x !== sn) : [...stop, sn])} />
                <span>Also turn off auto-download for the rest of {seasonName(sn).toLowerCase()} ({plural(n, 'episode')})</span>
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
              ? <><button disabled={busy} onClick={() => { if (doomed) onClose(); else { setConfirming(false); setErr(null); } }}>{doomed ? strings.common.cancel : strings.common.back}</button><button class="delete" disabled={busy || !chosen.length} onClick={remove}>{busy ? 'Deleting…' : `Delete ${plural(chosen.length, 'file')}`}</button></>
              : <><button disabled={!chosen.length || chosen.some((f) => f.missing)} onClick={() => setMoving(true)}><Icon name="out" size={16} />Move…</button>
                <button class="danger" disabled={!chosen.length} onClick={() => setConfirming(true)}><Icon name="trash" size={16} />Delete…</button></>}
          </div>
        </div>
      )}
      {looking && <FileDetails file={looking} title={fileTitle(media.title, looking)} onClose={() => setLooking(null)} />}
    </Modal>
  );
}
