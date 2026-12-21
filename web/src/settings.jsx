import { useState, useEffect } from 'preact/hooks';
import { api } from './api.js';
import { Error, Spinner } from './components.jsx';

function Field({ label, value, onInput, type = 'text', hint, placeholder }) {
  return (
    <label class="field">
      <span>{label}</span>
      <input type={type} value={value ?? ''} placeholder={placeholder}
        onInput={(e) => onInput(type === 'number' ? Number(e.currentTarget.value) : e.currentTarget.value)} />
      {hint && <small class="muted">{hint}</small>}
    </label>
  );
}

function Toggle({ label, checked, onChange }) {
  return <label class="check"><input type="checkbox" checked={!!checked} onChange={() => onChange(!checked)} /> {label}</label>;
}

function Test({ service }) {
  const [res, setRes] = useState(null);
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    try { setRes(await api.post(`/settings/test/${service}`)); } catch (e) { setRes({ ok: false, message: e.message }); }
    setBusy(false);
  };
  return (
    <div class="test">
      <button class="small" disabled={busy} onClick={run}>{busy ? 'Testing…' : 'Test'}</button>
      {res && <pre class={res.ok ? 'ok' : 'reasons'}>{res.message}</pre>}
    </div>
  );
}

const list = (v) => (v || []).join(', ');
const unlist = (s) => s.split(',').map((x) => x.trim()).filter(Boolean);

export function Settings() {
  const [s, setS] = useState(null);
  const [err, setErr] = useState(null);
  const [saved, setSaved] = useState('');
  useEffect(() => { api.get('/settings').then(setS, setErr); }, []);
  if (!s) return err ? <Error error={err} /> : <Spinner />;

  // set('tmdb.apiKey', v) updates a nested field.
  const set = (path, v) => {
    const next = structuredClone(s);
    const keys = path.split('.');
    let o = next;
    keys.slice(0, -1).forEach((k) => (o = o[k]));
    o[keys.at(-1)] = v;
    setS(next);
    setSaved('');
  };
  const save = async () => {
    setErr(null);
    try { setS(await api.put('/settings', s)); setSaved('Saved'); } catch (e) { setErr(e); }
  };
  const torznab = s.indexers.torznab || [];
  const p = s.profile;

  return (
    <section class="settings">
      <fieldset>
        <legend>TMDB</legend>
        <Field label="API key or read access token" type="password" value={s.tmdb.apiKey} onInput={(v) => set('tmdb.apiKey', v)}
          hint="Free at themoviedb.org → Settings → API" />
        <div class="row">
          <Field label="Language" value={s.tmdb.language} onInput={(v) => set('tmdb.language', v)} placeholder="en-US" />
          <Field label="Region" value={s.tmdb.region} onInput={(v) => set('tmdb.region', v)} placeholder="NL" hint="For streaming providers and release dates" />
        </div>
        <Test service="tmdb" />
      </fieldset>

      <fieldset>
        <legend>qBittorrent</legend>
        <Field label="URL" value={s.qbittorrent.url} onInput={(v) => set('qbittorrent.url', v)} placeholder="http://qbittorrent:8888" />
        <Field label="Username" value={s.qbittorrent.username} onInput={(v) => set('qbittorrent.username', v)} />
        <Field label="Password" type="password" value={s.qbittorrent.password} onInput={(v) => set('qbittorrent.password', v)} />
        <div class="row">
          <Field label="Movie category" value={s.qbittorrent.movieCategory} onInput={(v) => set('qbittorrent.movieCategory', v)} />
          <Field label="TV category" value={s.qbittorrent.tvCategory} onInput={(v) => set('qbittorrent.tvCategory', v)} />
        </div>
        <Field label="Movies download folder" value={s.paths.moviesSavePath} onInput={(v) => set('paths.moviesSavePath', v)}
          hint="Leave empty to use the category's save path (recommended)." />
        <Field label="TV download folder" value={s.paths.tvSavePath} onInput={(v) => set('paths.tvSavePath', v)} />
        <Test service="qbittorrent" />
      </fieldset>

      <fieldset>
        <legend>Library and import</legend>
        <Field label="Movies library" value={s.paths.moviesLibrary} onInput={(v) => set('paths.moviesLibrary', v)} placeholder="/data/Movies" />
        <Field label="Series library" value={s.paths.tvLibrary} onInput={(v) => set('paths.tvLibrary', v)} placeholder="/data/Series" />
        <div class="row">
          <Field label="qBittorrent path prefix" value={s.paths.downloadMap.from} onInput={(v) => set('paths.downloadMap.from', v)}
            hint="Only if qBittorrent mounts downloads at another path" />
          <Field label="…is here for seer" value={s.paths.downloadMap.to} onInput={(v) => set('paths.downloadMap.to', v)} />
        </div>
        <div class="row">
          <Field label="seer path prefix" value={s.paths.jellyfinMap.from} onInput={(v) => set('paths.jellyfinMap.from', v)} placeholder="/data" />
          <Field label="…is here for Jellyfin" value={s.paths.jellyfinMap.to} onInput={(v) => set('paths.jellyfinMap.to', v)} placeholder="/media" />
        </div>
        <Toggle label="Rename files (off keeps the release file name)" checked={s.import.renameFiles} onChange={(v) => set('import.renameFiles', v)} />
        <Toggle label="Remove torrent and its data after import" checked={s.import.removeAfterImport} onChange={(v) => set('import.removeAfterImport', v)} />
        <Field label="Blocked file extensions" value={list(s.import.blockedExtensions)} onInput={(v) => set('import.blockedExtensions', unlist(v))}
          hint="A torrent containing any of these is removed and blocklisted" />
        <Field label="Strikes before a stalled or unimportable download is replaced" type="number" value={s.import.strikeLimit}
          onInput={(v) => set('import.strikeLimit', v)} hint="Checked every 5 minutes" />
      </fieldset>

      <fieldset>
        <legend>Jellyfin</legend>
        <Field label="URL" value={s.jellyfin.url} onInput={(v) => set('jellyfin.url', v)} placeholder="http://jellyfin:8096" />
        <Field label="API key" type="password" value={s.jellyfin.apiKey} onInput={(v) => set('jellyfin.apiKey', v)}
          hint="Dashboard → API Keys" />
        <Field label="Public URL for links" value={s.jellyfin.publicUrl} onInput={(v) => set('jellyfin.publicUrl', v)}
          placeholder="https://jellyfin.example.com" hint="What your browser uses; empty = same as URL" />
        <Test service="jellyfin" />
        <button class="small" onClick={() => api.post('/jellyfin/sync').then(() => setSaved('Jellyfin import started'))}>Import library now</button>
      </fieldset>

      <fieldset>
        <legend>Subtitles</legend>
        <Toggle label="Find subtitles after import" checked={s.subtitles.enabled} onChange={(v) => set('subtitles.enabled', v)} />
        <Field label="Languages" value={list(s.subtitles.languages)} onInput={(v) => set('subtitles.languages', unlist(v))}
          hint="ISO codes, e.g. en or en, nl. A subtitle track inside the video counts; OpenSubtitles is only the fallback." />
        <Field label="OpenSubtitles.com API key" type="password" value={s.subtitles.openSubtitlesApiKey}
          onInput={(v) => set('subtitles.openSubtitlesApiKey', v)} hint="opensubtitles.com → Profile → API consumers" />
        <div class="row">
          <Field label="Username" value={s.subtitles.openSubtitlesUsername} onInput={(v) => set('subtitles.openSubtitlesUsername', v)} />
          <Field label="Password" type="password" value={s.subtitles.openSubtitlesPassword} onInput={(v) => set('subtitles.openSubtitlesPassword', v)} />
        </div>
        <Toggle label="Prefer subtitles without hearing-impaired cues (and strip them)" checked={s.subtitles.preferNonHI}
          onChange={(v) => set('subtitles.preferNonHI', v)} />
      </fieldset>

      <fieldset>
        <legend>Indexers</legend>
        {[['yts', 'YTS (movies)'], ['eztv', 'EZTV (TV)'], ['tpb', 'The Pirate Bay (apibay)']].map(([k, l]) => (
          <div class="indexer" key={k}>
            <Toggle label={l} checked={s.indexers[k].enabled} onChange={(v) => set(`indexers.${k}.enabled`, v)} />
            <Field label="Base URL" value={s.indexers[k].baseUrl} onInput={(v) => set(`indexers.${k}.baseUrl`, v)} />
          </div>
        ))}
        <h4>Torznab (Jackett / Prowlarr)</h4>
        {torznab.map((t, i) => (
          <div class="indexer" key={i}>
            <Toggle label="Enabled" checked={t.enabled} onChange={(v) => set(`indexers.torznab.${i}.enabled`, v)} />
            <Field label="Name" value={t.name} onInput={(v) => set(`indexers.torznab.${i}.name`, v)} />
            <Field label="Torznab URL" value={t.url} onInput={(v) => set(`indexers.torznab.${i}.url`, v)} />
            <Field label="API key" type="password" value={t.apiKey} onInput={(v) => set(`indexers.torznab.${i}.apiKey`, v)} />
            <button class="small danger" onClick={() => set('indexers.torznab', torznab.filter((_, j) => j !== i))}>Remove</button>
          </div>
        ))}
        <button class="small" onClick={() => set('indexers.torznab', [...torznab, { name: '', url: '', apiKey: '', enabled: true }])}>Add Torznab feed</button>
        <Test service="indexers" />
      </fieldset>

      <fieldset>
        <legend>Quality</legend>
        <Field label="Movie resolutions, best first" value={list(p.resolutions)} onInput={(v) => set('profile.resolutions', unlist(v))}
          hint="Others are rejected. E.g. 2160p, 1080p" />
        <Field label="TV resolutions, best first" value={list(p.tvResolutions)} onInput={(v) => set('profile.tvResolutions', unlist(v))} />
        <Field label="Minimum seeders" type="number" value={p.minSeeders} onInput={(v) => set('profile.minSeeders', v)} />
        <div class="row">
          <Field label="Movie min MB" type="number" value={p.movieMinMB} onInput={(v) => set('profile.movieMinMB', v)} />
          <Field label="Movie max MB" type="number" value={p.movieMaxMB} onInput={(v) => set('profile.movieMaxMB', v)} />
        </div>
        <div class="row">
          <Field label="Episode min MB" type="number" value={p.episodeMinMB} onInput={(v) => set('profile.episodeMinMB', v)} />
          <Field label="Episode max MB" type="number" value={p.episodeMaxMB} onInput={(v) => set('profile.episodeMaxMB', v)} />
        </div>
        <Field label="Preferred words" value={list(p.preferredWords)} onInput={(v) => set('profile.preferredWords', unlist(v))} />
        <Field label="Blocked words" value={list(p.blockedWords)} onInput={(v) => set('profile.blockedWords', unlist(v))} />
        <Toggle label="Prefer x265/HEVC (smaller files)" checked={p.preferX265} onChange={(v) => set('profile.preferX265', v)} />
        <Toggle label="Wait for the digital release before searching movies" checked={p.waitForDigital} onChange={(v) => set('profile.waitForDigital', v)} />
        <Field label="Without a known digital date, wait this many days after the cinema release" type="number" value={p.digitalFallbackDays} onInput={(v) => set('profile.digitalFallbackDays', v)} />
        <Field label="Search for missing items every (minutes)" type="number" value={s.searchIntervalMinutes}
          onInput={(v) => set('searchIntervalMinutes', v)} />
      </fieldset>

      <Error error={err} />
      <div class="savebar">
        <button class="primary" onClick={save}>Save</button> <span class="muted">{saved}</span>
      </div>
    </section>
  );
}
