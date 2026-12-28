// Settings → Sonarr and Radarr: a one-time import with a preview.
import { useEffect, useState } from 'preact/hooks';
import { api } from './api.js';
import { Drawer, Error, Progress, QualitySelect, Spinner } from './components.jsx';
import { Icon } from './icons.jsx';
import { plural } from './format.js';
import { strings } from './strings.js';

const APPS = [['sonarr', 'Sonarr', 'http://sonarr:8989'], ['radarr', 'Radarr', 'http://radarr:7878']];
const kind = (app) => (app.type === 'tv' ? 'series' : app.titles === 1 ? 'movie' : 'movies');

const Line = ({ icon = 'check', status = 'ok', children }) => <li class={status}><Icon name={icon} /><span class="wrap">{children}</span></li>;
const Titles = ({ list }) => <ul class="plain-list small">{list.map((t) => <li key={t}>{t}</li>)}</ul>;

function Found({ app, qualities, setQuality, defaults }) {
  const [open, setOpen] = useState(false);
  const lost = app.files - app.filesFound;
  return (
    <fieldset>
      <legend>{app.app}</legend>
      <ul class="steps">
        <Line><strong>{app.titles} {kind(app)}</strong> {app.monitored} with auto-download on{app.known ? `, ${app.known} already in seer` : ''}</Line>
        <Line icon="search"><strong>{app.missing} missing</strong> {app.missing ? 'searched after the import' : ''}{app.upcoming ? `. ${app.upcoming} more ${app.upcoming === 1 ? 'is' : 'are'} not out yet` : ''}</Line>
        {app.files > 0 && (
          <Line icon={lost ? 'warn' : 'check'} status={lost ? 'warn' : 'ok'}>
            <strong>{lost ? `${app.filesFound} of ${plural(app.files, 'file')} found on disk` : `${plural(app.files, 'file')} found on disk`}</strong>{' '}
            {lost ? `The rest isn't downloaded again, but gets no subtitles. For example ${app.fileExample}` : 'none of these are downloaded again'}
          </Line>
        )}
        <Line icon="info"><strong>{plural(app.blocked, 'blocked download')}</strong></Line>
        {app.notFound.length > 0 && <Line icon="warn" status="warn"><strong>{app.notFound.length} not on TMDB</strong> these are left out</Line>}
      </ul>
      {app.notFound.length > 0 && <Drawer small title="Titles not on TMDB" open={open} onToggle={() => setOpen(!open)}><Titles list={app.notFound} /></Drawer>}
      {app.profiles.length > 0 && <h3>{strings.quality.title}</h3>}
      <div class="fields">
        {app.profiles.map((p) => (
          <label class="field" key={p.key}>
            <span class="field-label">{p.name}</span>
            <QualitySelect value={qualities[p.key]} onChange={(v) => setQuality(p.key, v)} defaults={defaults[app.type]} />
            <small class="muted">Used by {p.titles} {p.titles === 1 && app.type === 'movie' ? 'movie' : app.type === 'tv' ? 'series' : 'movies'}</small>
          </label>
        ))}
      </div>
    </fieldset>
  );
}

function Outcome({ st, again }) {
  return (
    <>
      <ul class="steps" role="status">
        {st.error
          ? <Line icon="x" status="fail"><strong>The import stopped after {st.done} of {st.total}</strong> {st.error}. You can run it again; nothing is added twice.</Line>
          : <Line><strong>Import finished</strong> {st.series} series and {plural(st.movies, 'movie')} are in your library</Line>}
        <Line><strong>{plural(st.requests, 'new request')}</strong> for what is missing or not out yet</Line>
        <Line><strong>{plural(st.files, 'file')} added</strong> and {plural(st.blocked, 'download')} blocked</Line>
      </ul>
      {st.problems.length > 0 && (
        <>
          <h3>Not brought over completely</h3>
          <ul class="steps">{st.problems.map((p, i) => <Line key={i} icon="warn" status="warn"><strong>{p.title}</strong> {p.reason}</Line>)}</ul>
        </>
      )}
      <div class="actions arr-actions">
        <a class="button primary" href="#/library">Open the library</a>
        <button type="button" onClick={again}>Import again</button>
      </div>
    </>
  );
}

export function ArrImport({ defaults }) {
  const [st, setSt] = useState(null);
  const [form, setForm] = useState({ sonarr: { url: '', apiKey: '' }, radarr: { url: '', apiKey: '' } });
  const [preview, setPreview] = useState(null);
  const [qualities, setQualities] = useState({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const [again, setAgain] = useState(false);

  const load = () => api.get('/arr/import').then((x) => { setSt(x); setErr(null); }, setErr);
  useEffect(() => { load(); }, []);
  useEffect(() => {
    if (!st?.running) return;
    const t = setInterval(load, 1000);
    return () => clearInterval(t);
  }, [st?.running]);

  const run = async (fn) => {
    setBusy(true); setErr(null);
    try { await fn(); } catch (e) { setErr(e); }
    setBusy(false);
  };
  const look = (e) => {
    e.preventDefault();
    run(async () => {
      const p = await api.post('/arr/preview', form);
      setQualities(Object.fromEntries(p.apps.flatMap((a) => a.profiles.map((x) => [x.key, x.suggested]))));
      setPreview(p);
    });
  };
  const start = () => run(async () => {
    await api.post('/arr/import', { id: preview.id, qualities });
    setPreview(null); setAgain(false);
    setForm({ sonarr: { url: '', apiKey: '' }, radarr: { url: '', apiKey: '' } });
    await load();
  });
  const edit = (app, key) => (e) => setForm({ ...form, [app]: { ...form[app], [key]: e.currentTarget.value } });

  if (!st) return err ? <Error error={err} /> : <Spinner />;
  if (st.running) {
    return (
      <div role="status">
        <p><strong>Importing {Math.min(st.done + 1, st.total)} of {st.total}</strong> {st.current}</p>
        <Progress value={st.total ? st.done / st.total : 0} />
        <p class="muted">You can leave this page; the import goes on.</p>
        <Error error={err} />
      </div>
    );
  }
  if (st.finished && !again) return <Outcome st={st} again={() => setAgain(true)} />;

  if (preview) {
    const total = preview.apps.reduce((n, a) => n + a.titles, 0);
    const blocked = preview.apps.reduce((n, a) => n + a.blocked, 0);
    return (
      <>
        {preview.apps.map((a) => <Found key={a.app} app={a} qualities={qualities} defaults={defaults} setQuality={(k, v) => setQualities({ ...qualities, [k]: v })} />)}
        <ul class="steps">
          <Line icon="warn" status="warn"><strong>Stop Sonarr and Radarr first</strong>, or everything is downloaded twice.</Line>
          <Line icon="info"><strong>Titles already in seer</strong> get the quality chosen above.</Line>
        </ul>
        <Error error={err} />
        <div class="actions arr-actions">
          <button type="button" class="primary" disabled={busy || !(total || blocked)} onClick={start}>{busy ? 'Starting…' : `Import ${plural(total, 'title')}`}</button>
          <button type="button" disabled={busy} onClick={() => { setPreview(null); setErr(null); }}>Back</button>
        </div>
      </>
    );
  }

  const filled = APPS.some(([k]) => form[k].url.trim() && form[k].apiKey.trim());
  return (
    <form onSubmit={look}>
      <p>Copies your titles, quality and blocked downloads. Monitored titles get auto-download. You see a preview first.</p>
      {APPS.map(([k, name, url]) => (
        <fieldset key={k}>
          <legend>{name}</legend>
          <div class="fields">
            <label class="field"><span class="field-label">URL</span>
              <input value={form[k].url} placeholder={url} autocomplete="off" spellcheck={false} onInput={edit(k, 'url')} /></label>
            <label class="field"><span class="field-label">API key</span>
              <input type="password" value={form[k].apiKey} autocomplete="new-password" onInput={edit(k, 'apiKey')} />
              <small class="muted">In {name}: Settings → General. Used once and not stored.</small></label>
          </div>
        </fieldset>
      ))}
      <p class="muted">Leave one empty to import only the other.</p>
      <Error error={err} />
      <button type="submit" class="primary" disabled={busy || !filled}>{busy ? 'Reading your library…' : 'Preview'}</button>
    </form>
  );
}
