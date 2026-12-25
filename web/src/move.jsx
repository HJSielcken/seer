// Moving files, or a running download, to the title they really are: pick the
// title, then the episodes of a series, and confirm.
import { useEffect, useState } from 'preact/hooks';
import { api } from './api.js';
import { clearCache, useFetch } from './hooks.js';
import { Badge, Error, Seg, Spinner, Switch, Thumb, typeName } from './components.jsx';
import { Modal, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { epNumbers, plural, seasonName } from './format.js';
import { libraryFirst } from './search.jsx';

const base = (path) => path.split('/').pop();
const named = (m) => `${m.title}${m.year ? ` (${m.year})` : ''}`;
const key = (season, episode) => `${season}/${episode}`;
const keysOf = (at) => (at ? at.episodes.map((e) => key(at.season, e)) : []);

// guess reads the title and year of a release name.
function guess(name) {
  const words = name.replace(/\.(mkv|mp4|avi|m4v|m?2?ts|webm|mov|wmv|mpe?g)$/i, '').replace(/^\[[^\]]*\]/, '').replace(/[._]+/g, ' ');
  const at = words.search(/[ ([-]+(s\d{1,2}( ?-? ?e\d+|\b)|\d{1,2}x\d{2}|(19|20)\d\d\b|2160p|1080[pi]|720p|480p|season \d)/i);
  return { title: (at > 0 ? words.slice(0, at) : words).trim(), year: Number(words.slice(1).match(/\b(19|20)\d\d\b/)?.[0]) || 0 };
}

// numbers reads the season and episodes of a file name.
function numbers(name) {
  const m = base(name).match(/s(\d{1,2})[ ._-]?e(\d{1,3})(?:-?e(\d{1,3}))?/i) || base(name).match(/\b(\d{1,2})x(\d{2,3})\b/);
  if (!m) return null;
  const first = Number(m[2]), last = Number(m[3]) || first;
  return { season: Number(m[1]), episodes: Array.from({ length: Math.max(1, last - first + 1) }, (_, i) => first + i) };
}

// partText is "season 2", "season 2, episode 5" or "3 episodes".
function partText(keys, whole) {
  const list = keys.map((k) => k.split('/').map(Number));
  const seasons = [...new Set(list.map(([s]) => s))];
  if (seasons.length !== 1) return plural(keys.length, 'episode');
  const season = seasonName(seasons[0]).toLowerCase();
  return whole ? season : `${season}, ${keys.length > 1 ? 'episodes' : 'episode'} ${epNumbers({ episodes: list.map(([, e]) => e) })}`;
}

function PickTitle({ files, from, single, onPick }) {
  const known = guess(files[0].release || base(files[0].path));
  const [q, setQ] = useState(known.title);
  const [term, setTerm] = useState(known.title);
  useEffect(() => {
    const t = setTimeout(() => setTerm(q.trim()), 350);
    return () => clearTimeout(t);
  }, [q]);
  const { data, error, loading } = useFetch(term ? `/discover/search?hidden=1&q=${encodeURIComponent(term)}` : null, 0, { keep: true });
  const { data: library } = useFetch('/library?hidden=1');
  const isFrom = (r) => r.type === from.type && r.tmdbId === from.tmdbId;
  const found = term ? libraryFirst(library || [], term, data?.results || []).filter((r) => single || r.type === 'tv') : [];
  // The year in the file name tells titles with the same name apart.
  const results = [...found.filter((r) => known.year && r.year === known.year), ...found.filter((r) => !known.year || r.year !== known.year)];
  return (
    <>
      <div class="picker-bar"><input type="search" aria-label="Search movies and series" placeholder={single ? 'Movie or series' : 'Series'} value={q} onInput={(e) => setQ(e.currentTarget.value)} autocomplete="off" spellcheck={false} /></div>
      <div class="picker-list">
        <Error error={error} />
        {term && loading && !results.length && <Spinner />}
        {term && data && !loading && !results.length && <p class="muted">Nothing found for “{term}”.</p>}
        {results.map((r) => {
          const here = isFrom(r) && r.type === 'movie';
          return (
            <button key={r.type + r.tmdbId} class="move-row" disabled={here} onClick={() => onPick(r)}>
              <Thumb path={r.posterPath} />
              <span class="grow"><strong>{r.title}</strong><span class="muted small">{[typeName(r.type), r.year].filter(Boolean).join(', ')}{here ? '. Has this file now' : ''}</span></span>
              {!here && (r.status ? <Badge status={r.status} /> : <span class="tag">Not in library</span>)}
              {!here && <Icon name="right" />}
            </button>
          );
        })}
      </div>
    </>
  );
}

// PickEpisode chooses the episode of one file.
function PickEpisode({ target, at, onPick }) {
  const seasons = [...new Set(target.episodes.map((e) => e.season))].sort((a, b) => (a === 0) - (b === 0) || a - b);
  const [season, setSeason] = useState(at?.season ?? seasons[0]);
  return (
    <>
      <div class="picker-bar">
        {seasons.length > 4
          ? <select aria-label="Season" value={season} onChange={(e) => setSeason(Number(e.currentTarget.value))}>{seasons.map((s) => <option key={s} value={s}>{seasonName(s)}</option>)}</select>
          : <Seg label="Season" value={season} onChange={setSeason} options={seasons.map((s) => [s, seasonName(s)])} />}
      </div>
      <div class="picker-list" key={season}>
        {target.episodes.filter((e) => e.season === season).map((e) => (
          <label class="manage-file" key={e.episode}>
            <input type="radio" name="move-episode" checked={at?.season === season && at.episodes.includes(e.episode)} onChange={() => onPick({ season, episodes: [e.episode] })} />
            <span class="ep-num">{e.episode}</span><strong class="grow">{e.title}</strong>
            {e.hasFile && <span class="tag have">Ready</span>}
          </label>
        ))}
      </div>
    </>
  );
}

// MoveTo asks where files go, and moves them.
//   from     the title they are at: {type, tmdbId, title, year}
//   files    [{path, release?, id or name}]
//   keeps    whether from keeps a file, so there is nothing to search again
//   here     the title a movie file goes to, when that is known already. Then it
//            asks whether from goes, instead of whether to search for it again.
//   running  they belong to a download that isn't in the library yet
//   lose     the episodes from loses: ["season/episode"]
//   whole    lose is a whole season
export function MoveTo({ from, files, keeps, here, running, lose = [], whole, post, onClose, onDone }) {
  const [step, setStep] = useState(here ? 'confirm' : 'title'); // title, episodes, file, confirm
  const [to, setTo] = useState(here || null);
  const [target, setTarget] = useState(null);
  const [places, setPlaces] = useState({}); // by path: {season, episodes}
  const [file, setFile] = useState(null); // whose episode is being chosen
  const [replace, setReplace] = useState(true);
  const [search, setSearch] = useState(true);
  const [removing, setRemoving] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);

  const one = files.length === 1;
  const tv = to?.type === 'tv';
  const pick = async (r) => {
    setTo(r); setTarget(null); setErr(null); setStep(r.type === 'tv' ? 'episodes' : 'confirm');
    try {
      const t = await api.get(`/library/target?type=${r.type}&tmdbId=${r.tmdbId}`);
      const there = new Set(t.episodes.map((e) => key(e.season, e.episode)));
      setPlaces(Object.fromEntries(files.map((f) => [f.path, numbers(f.path)]).filter(([, at]) => at && keysOf(at).every((k) => there.has(k)))));
      setTarget(t);
    } catch (e) { setErr(e); }
  };
  useEffect(() => { if (here) pick(here); }, []);
  const back = () => { setErr(null); setStep(step === 'file' || (step === 'confirm' && tv) ? 'episodes' : 'title'); };

  const chosen = tv ? files.filter((f) => places[f.path]) : files;
  const keys = tv ? chosen.flatMap((f) => keysOf(places[f.path])) : [];
  const twice = new Set(keys).size !== keys.length;
  const same = tv && from.type === 'tv' && from.tmdbId === to.tmdbId;
  // In the same series, what moves away doesn't stand in the way.
  const taken = target && (tv ? target.episodes.some((e) => e.hasFile && keys.includes(key(e.season, e.episode)) && !(same && lose.includes(key(e.season, e.episode)))) : target.hasFile);
  const lost = same ? lose.filter((k) => !keys.includes(k)) : lose;
  const missing = !here && !keeps && (from.type === 'movie' || lost.length > 0);
  // Two movies can have the same name and year.
  const old = named(from) === named(to || {}) ? `the other ${named(from)}` : named(from);
  const lostText = from.type === 'movie' ? old : `${named(from)}, ${partText(lost, whole && lost.length === lose.length)}`;

  const move = async () => {
    setBusy(true); setErr(null);
    try {
      const body = { type: to.type, tmdbId: to.tmdbId, replace: !!taken && replace, search: missing && search, removeTitle: removing,
        files: (tv ? chosen : files.slice(0, 1)).map((f) => ({ id: f.id, name: f.name, ...places[f.path] })) };
      const r = await api.post(post, body);
      if (r.problems.length) toast(r.problems.join(' '), true);
      toast(running ? `This download is for ${named(to)} now.` : `${one ? 'File' : plural(r.moved, 'file')} moved to ${named(to)}${r.removed ? `, and ${old} is no longer in the library` : ''}.`);
      if (r.removed) clearCache();
      onDone();
    } catch (e) { setErr(e); setBusy(false); }
  };

  const about = one ? base(files[0].path) : plural(files.length, 'file');
  const foot = (text, ok, go) => (
    <div class="manage-foot">
      <strong>{text}</strong>
      <div class="actions"><button class="plain" onClick={back}>Back</button><button class="primary" disabled={!ok} onClick={go}>Next</button></div>
    </div>
  );
  const at = places[(one ? files[0] : file)?.path];
  const place = (f, v) => setPlaces({ ...places, [f.path]: v });

  if (step === 'title') {
    return <Modal title="Move to which title?" about={about} class="picker move" onClose={onClose}><PickTitle files={files} from={from} single={one || running} onPick={pick} /></Modal>;
  }
  if (step !== 'confirm') {
    const choosing = one || step === 'file';
    return (
      <Modal title={choosing ? 'Which episode is it?' : 'Do these episodes match?'} about={step === 'file' ? base(file.path) : `${named(to)}${one ? `. ${about}` : ''}`} class="picker move" onClose={onClose}>
        <Error error={err} />
        {!target && !err && <div class="picker-list"><Spinner /></div>}
        {target && choosing && <PickEpisode key={file?.path} target={target} at={at} onPick={(v) => place(one ? files[0] : file, v)} />}
        {target && !choosing && (
          <div class="picker-list">
            {files.map((f) => {
              const p = places[f.path];
              const e = p && target.episodes.find((x) => x.season === p.season && x.episode === p.episodes[0]);
              return (
                <button class="move-row" key={f.path} onClick={() => { setFile(f); setStep('file'); }}>
                  <span class="grow"><strong class={p ? '' : 'muted'}>{p ? `${p.season ? `S${p.season} E` : 'Special '}${epNumbers(p)}. ${e?.title || ''}` : running ? 'Not used' : 'Stays where it is'}</strong><span class="muted small wrap">{base(f.path)}</span></span>
                  <Icon name="right" />
                </button>
              );
            })}
          </div>
        )}
        {step === 'file' ? (
          <div class="manage-foot">
            <button class="plain" onClick={() => { place(file, undefined); setStep('episodes'); }}>{running ? "Don't use it" : 'Leave it'}</button>
            <div class="actions"><button class="primary" onClick={() => setStep('episodes')}>Done</button></div>
          </div>
        ) : foot(twice ? 'Two files have the same episode' : one ? (at ? partText(keysOf(at)).replace(/^./, (c) => c.toUpperCase()) : 'Nothing chosen') : `${chosen.length} of ${files.length} matched`,
          chosen.length > 0 && !twice, () => setStep('confirm'))}
      </Modal>
    );
  }
  return (
    <Modal title={`Move to ${named(to)}${tv ? `, ${partText(keys)}` : ''}?`} about={about} class="ask move" busy={busy} onClose={onClose}>
      <Error error={err} />
      {!target && !err && <Spinner />}
      {taken && (
        <div role="radiogroup" aria-label={`${named(to)} has a file already`}>
          <p>{tv ? `${named(to)} has ${keys.length > 1 ? 'some of these episodes' : 'this episode'} already.` : `${named(to)} has a file already.`}</p>
          {[[true, 'Replace it'], [false, 'Keep both']].map(([v, label]) => (
            <label class="manage-option" key={label}><input type="radio" name="move-replace" checked={replace === v} onChange={() => setReplace(v)} /><strong>{label}</strong></label>
          ))}
        </div>
      )}
      {target && missing && <Switch label={`Search again for ${lostText}`} checked={search} onChange={setSearch} />}
      {target && here && !keeps && <Switch label={`Remove ${old} from the library`} checked={removing} onChange={setRemoving} />}
      <div class="actions">
        <button class="plain" disabled={busy} onClick={here ? onClose : back}>{here ? 'Cancel' : 'Back'}</button>
        <button class="primary" disabled={busy || !target} onClick={move}>{busy ? 'Moving…' : running ? 'Move download' : one ? 'Move file' : `Move ${plural(chosen.length, 'file')}`}</button>
      </div>
    </Modal>
  );
}

// MoveDownload is MoveTo for one that still runs.
export function MoveDownload({ d, onClose, onDone }) {
  const { data, error } = useFetch(`/downloads/${d.id}/files`, 0, { fresh: true });
  const videos = (data || []).filter((f) => f.kind === 'video');
  if (!data) return <Modal title="Move to which title?" about={d.title} class="picker move" onClose={onClose}><div class="picker-list">{error ? <Error error={error} /> : <Spinner />}</div></Modal>;
  // Without a list yet it can only be a movie, which needs none.
  const files = videos.length ? videos.map((f) => ({ path: f.name, name: f.name, release: d.title })) : [{ path: d.title, release: d.title }];
  const lose = (d.episodes || []).map((e) => key(d.season, e));
  return <MoveTo running from={{ type: d.mediaType, tmdbId: d.tmdbId, title: d.mediaTitle, year: d.mediaYear }} files={files} keeps={d.upgrade}
    lose={lose} whole={lose.length > 1} post={`/downloads/${d.id}/move`} onClose={onClose} onDone={onDone} />;
}
