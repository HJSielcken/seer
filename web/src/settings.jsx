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

// ListField edits a comma-separated list; it keeps the raw text while you
// type so "en, " doesn't lose its comma.
function ListField({ label, value, onInput, hint, placeholder }) {
  const [text, setText] = useState(list(value));
  useEffect(() => { if (unlist(text).join() !== (value || []).join()) setText(list(value)); }, [value]);
  return (
    <label class="field">
      <span>{label}</span>
      <input value={text} placeholder={placeholder}
        onInput={(e) => { setText(e.currentTarget.value); onInput(unlist(e.currentTarget.value)); }} />
      {hint && <small class="muted">{hint}</small>}
    </label>
  );
}

function Select({ label, value, options, onChange }) {
  return (
    <label class="field">
      <span>{label}</span>
      <select value={value} onChange={(e) => onChange(e.currentTarget.value)}>
        {options.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select>
    </label>
  );
}

const eventKinds = [
  ['requested', 'Requested'], ['approved', 'Approved'], ['declined', 'Declined'], ['grabbed', 'Download started'],
  ['imported', 'Ready to watch'], ['failed', 'Failed'], ['removed', 'Torrent gone'], ['subtitle', 'Subtitle added'], ['deleted', 'Removed from library'],
];

function Events({ value, onChange }) {
  const v = value || [];
  return (
    <div class="events">
      <span class="muted small">Send for (none ticked = everything):</span>
      {eventKinds.map(([k, l]) => (
        <Toggle key={k} label={l} checked={v.includes(k)} onChange={(on) => onChange(on ? [...v, k] : v.filter((x) => x !== k))} />
      ))}
    </div>
  );
}

function NotifyTest({ body, before }) {
  const [res, setRes] = useState(null);
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    setRes(null);
    try {
      if (before) await before();
      await api.post('/notify/test', body);
      setRes({ ok: true, message: 'Sent. Check your inbox or channel.' });
    } catch (e) { setRes({ ok: false, message: e.message }); }
    setBusy(false);
  };
  return (
    <div class="test">
      <button class="small" disabled={busy} onClick={run}>{busy ? 'Sending…' : body.kind === 'email' ? 'Send test email and save' : 'Save and send test'}</button>
      {res && <pre class={res.ok ? 'ok' : 'reasons'}>{res.message}</pre>}
    </div>
  );
}

function UsersTable() {
  const [users, setUsers] = useState(null);
  const load = () => api.get('/users').then(setUsers, () => setUsers([]));
  useEffect(() => { load(); }, []);
  if (!users) return <Spinner />;
  if (!users.length) return <p class="muted small">Nobody has signed in with Jellyfin yet.</p>;
  const toggle = async (u) => { await api.patch(`/users/${u.id}`, { autoApprove: !u.autoApprove }); load(); };
  return (
    <table class="users">
      <thead><tr><th>User</th><th>Role</th><th>Requests</th><th>Last seen</th></tr></thead>
      <tbody>
        {users.map((u) => (
          <tr key={u.id}>
            <td>{u.name}{u.email && <div class="muted small">{u.email}</div>}</td>
            <td>{u.admin ? 'Admin' : 'User'}</td>
            <td>{u.admin ? <span class="muted">always approved</span>
              : <Toggle label="Auto-approve" checked={u.autoApprove} onChange={() => toggle(u)} />}</td>
            <td class="muted small">{u.lastSeen ? new Date(u.lastSeen).toLocaleString() : ''}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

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
  const saveQuiet = async () => setS(await api.put('/settings', s));
  const n = s.notify || { webhooks: [], email: {} };
  const hooks = n.webhooks || [];
  const em = n.email || {};
  const users = s.users || {};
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
        <ListField label="Blocked file extensions" value={s.import.blockedExtensions} onInput={(v) => set('import.blockedExtensions', v)}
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
        <ListField label="Languages" value={s.subtitles.languages} onInput={(v) => set('subtitles.languages', v)}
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
        {[['yts', 'YTS (movies)'], ['eztv', 'EZTV (TV)'], ['tpb', 'The Pirate Bay (apibay)'], ['limetorrents', 'LimeTorrents']].map(([k, l]) => (
          <div class="indexer" key={k}>
            <Toggle label={l} checked={s.indexers[k].enabled} onChange={(v) => set(`indexers.${k}.enabled`, v)} />
            <Field label="Base URL" value={s.indexers[k].baseUrl} onInput={(v) => set(`indexers.${k}.baseUrl`, v)} />
          </div>
        ))}
        <h4>Torznab (Jackett / Prowlarr)</h4>
        <p class="muted small">1337x, ExtraTorrent and RuTracker sit behind a Cloudflare challenge, so seer can't search them directly. Add them here through Jackett or Prowlarr.</p>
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
        <ListField label="Movie resolutions, best first" value={p.resolutions} onInput={(v) => set('profile.resolutions', v)}
          hint="Others are rejected. E.g. 2160p, 1080p" />
        <ListField label="TV resolutions, best first" value={p.tvResolutions} onInput={(v) => set('profile.tvResolutions', v)} />
        <Field label="Minimum seeders" type="number" value={p.minSeeders} onInput={(v) => set('profile.minSeeders', v)} />
        <div class="row">
          <Field label="Movie min MB" type="number" value={p.movieMinMB} onInput={(v) => set('profile.movieMinMB', v)} />
          <Field label="Movie max MB" type="number" value={p.movieMaxMB} onInput={(v) => set('profile.movieMaxMB', v)} />
        </div>
        <div class="row">
          <Field label="Episode min MB" type="number" value={p.episodeMinMB} onInput={(v) => set('profile.episodeMinMB', v)} />
          <Field label="Episode max MB" type="number" value={p.episodeMaxMB} onInput={(v) => set('profile.episodeMaxMB', v)} />
        </div>
        <ListField label="Preferred words" value={p.preferredWords} onInput={(v) => set('profile.preferredWords', v)} />
        <ListField label="Blocked words" value={p.blockedWords} onInput={(v) => set('profile.blockedWords', v)} />
        <Toggle label="Prefer x265/HEVC (smaller files)" checked={p.preferX265} onChange={(v) => set('profile.preferX265', v)} />
        <Toggle label="Wait for the digital release before searching movies" checked={p.waitForDigital} onChange={(v) => set('profile.waitForDigital', v)} />
        <Field label="Without a known digital date, wait this many days after the cinema release" type="number" value={p.digitalFallbackDays} onInput={(v) => set('profile.digitalFallbackDays', v)} />
        <Field label="Search for missing items every (minutes)" type="number" value={s.searchIntervalMinutes}
          onInput={(v) => set('searchIntervalMinutes', v)} />
      </fieldset>

      <fieldset>
        <legend>Users</legend>
        <p class="muted small">Everyone signs in with their Jellyfin account. Jellyfin admins are seer admins; others can browse and request.</p>
        <Toggle label="Approve requests from new users automatically" checked={users.autoApprove} onChange={(v) => set('users.autoApprove', v)} />
        <Field label="Requests per user per week (0 = no limit)" type="number" value={users.weeklyLimit} onInput={(v) => set('users.weeklyLimit', v)} />
        <ListField label="Only these Jellyfin users may sign in" value={users.allowed} onInput={(v) => set('users.allowed', v)}
          hint="Comma-separated user names; empty lets every Jellyfin user in. Admins can always sign in." />
        <UsersTable />
      </fieldset>

      <fieldset>
        <legend>Email</legend>
        <Toggle label="Enable email notifications" checked={em.enabled} onChange={(v) => set('notify.email.enabled', v)} />
        <div class="row">
          <Field label="Host" value={em.host} onInput={(v) => set('notify.email.host', v)} placeholder="smtp.example.com" />
          <Field label="Port" type="number" value={em.port} onInput={(v) => set('notify.email.port', v)} hint="25, 465 or 587" />
        </div>
        <div class="row">
          <Field label="Username" value={em.username} onInput={(v) => set('notify.email.username', v)} />
          <Field label="Password" type="password" value={em.password} onInput={(v) => set('notify.email.password', v)} />
        </div>
        <Toggle label="SMTPS (TLS from the start, usually port 465; off uses STARTTLS)" checked={em.smtps} onChange={(v) => set('notify.email.smtps', v)} />
        <Toggle label="Ignore certificate errors (not recommended)" checked={em.insecureSkipVerify} onChange={(v) => set('notify.email.insecureSkipVerify', v)} />
        <Field label="From address" value={em.from} onInput={(v) => set('notify.email.from', v)} placeholder="seer <noreply@example.com>"
          hint="Use an address your mail server lets you send from." />
        <ListField label="Send to" value={em.to} onInput={(v) => set('notify.email.to', v)} placeholder="you@example.com"
          hint="Gets every selected event. People who request something also get mail about their own requests if they set an address on their Requests page." />
        <Events value={em.events} onChange={(v) => set('notify.email.events', v)} />
        <NotifyTest body={{ kind: 'email' }} before={saveQuiet} />
      </fieldset>

      <fieldset>
        <legend>Webhooks</legend>
        <Field label="seer address for links" value={n.seerUrl} onInput={(v) => set('notify.seerUrl', v)} placeholder="https://seer.example.com"
          hint="Used for links in emails" />
        {hooks.map((h, i) => (
          <div class="indexer" key={i}>
            <div class="row">
              <Field label="Name" value={h.name} onInput={(v) => set(`notify.webhooks.${i}.name`, v)} />
              <Select label="Format" value={h.format || 'json'} onChange={(v) => set(`notify.webhooks.${i}.format`, v)}
                options={[['json', 'JSON'], ['discord', 'Discord'], ['ntfy', 'ntfy'], ['gotify', 'Gotify']]} />
            </div>
            <Field label="URL" value={h.url} onInput={(v) => set(`notify.webhooks.${i}.url`, v)}
              placeholder={{ discord: 'https://discord.com/api/webhooks/…', ntfy: 'https://ntfy.sh/your-topic', gotify: 'https://gotify.example.com/message' }[h.format] || 'https://…'} />
            {(h.format === 'ntfy' || h.format === 'gotify') && (
              <Field label={h.format === 'gotify' ? 'App token' : 'Access token (optional)'} type="password" value={h.token} onInput={(v) => set(`notify.webhooks.${i}.token`, v)} />
            )}
            <Events value={h.events} onChange={(v) => set(`notify.webhooks.${i}.events`, v)} />
            <NotifyTest body={{ kind: 'webhook', index: i }} before={saveQuiet} />
            <button class="small danger" onClick={() => set('notify.webhooks', hooks.filter((_, j) => j !== i))}>Remove</button>
          </div>
        ))}
        <button class="small" onClick={() => set('notify.webhooks', [...hooks, { name: '', url: '', format: 'discord', events: [] }])}>Add webhook</button>
      </fieldset>

      <Error error={err} />
      <div class="savebar">
        <button class="primary" onClick={save}>Save</button> <span class="muted">{saved}</span>
      </div>
    </section>
  );
}
