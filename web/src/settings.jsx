// Settings: a short version in sentences, and every setting by section
// (#/settings/{section}). Both edit the same draft, saved from one bar.
import { createContext } from 'preact';
import { useContext, useEffect, useRef, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch, useRefresh } from './hooks.js';
import { Check, Error, Skeleton } from './components.jsx';
import { useCommands } from './commands.js';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { ArrImport } from './arr.jsx';
import { Backup } from './backup.jsx';
import { SECTIONS } from './settings-sections.js';

const Draft = createContext(null); // {s, saved, set, save, dirty}
const at = (o, path) => path.split('.').reduce((v, k) => v?.[k], o);
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

// useSetting binds one value of the draft by its path, e.g. "tmdb.apiKey".
function useSetting(path) {
  const { s, saved, set } = useContext(Draft);
  const value = at(s, path);
  return { value, onChange: (v) => set(path, v), changed: !same(value ?? null, at(saved, path) ?? null) };
}

// ---------------------------------------------------------------- fields

const Label = ({ children, changed }) => <span class="field-label">{children}{changed && <span class="changed">Changed</span>}</span>;

function Field({ path, label, type = 'text', hint, placeholder, unit }) {
  const { value, onChange, changed } = useSetting(path);
  return (
    <label class="field">
      <Label changed={changed}>{label}</Label>
      <span class="with-unit">
        <input type={type} value={value ?? ''} placeholder={placeholder} autocomplete={type === 'password' ? 'new-password' : 'off'} spellcheck={false}
          min={type === 'number' ? 0 : undefined}
          onInput={(e) => onChange(type === 'number' ? Number(e.currentTarget.value) : e.currentTarget.value)} />
        {unit && <span class="unit">{unit}</span>}
      </span>
      {hint && <small class="muted">{hint}</small>}
    </label>
  );
}

function Toggle({ path, label, hint }) {
  const { value, onChange, changed } = useSetting(path);
  return (
    <label class="switch">
      <span><Label changed={changed}>{label}</Label>{hint && <small class="muted">{hint}</small>}</span>
      <input type="checkbox" role="switch" checked={!!value} onChange={() => onChange(!value)} />
    </label>
  );
}

function Select({ path, label, options }) {
  const { value, onChange, changed } = useSetting(path);
  return (
    <label class="field">
      <Label changed={changed}>{label}</Label>
      <select value={value || options[0][0]} onChange={(e) => onChange(e.currentTarget.value)}>
        {options.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select>
    </label>
  );
}

// Tags edits a list of words. Enter, a comma or leaving the field adds one.
function Tags({ path, label, hint, placeholder = 'Add' }) {
  const { value, onChange, changed } = useSetting(path);
  const list = value || [];
  const [text, setText] = useState('');
  const add = () => {
    const more = text.split(',').map((x) => x.trim()).filter((x) => x && !list.includes(x));
    if (more.length) onChange([...list, ...more]);
    setText('');
  };
  return (
    <div class="field wide">
      <Label changed={changed}>{label}</Label>
      <div class="tags">
        {list.map((v) => <button key={v} type="button" aria-label={`Remove ${v}`} title={`Remove ${v}`} onClick={() => onChange(list.filter((x) => x !== v))}>{v}<Icon name="x" size={14} /></button>)}
        <input aria-label={`Add to ${label}`} placeholder={placeholder} value={text} autocomplete="off" spellcheck={false}
          onInput={(e) => setText(e.currentTarget.value)} onBlur={add}
          onKeyDown={(e) => {
            if (e.isComposing) return;
            if (e.key === 'Enter' || e.key === ',') { e.preventDefault(); add(); }
            else if (e.key === 'Backspace' && !text && list.length) onChange(list.slice(0, -1));
          }} />
      </div>
      {hint && <small class="muted">{hint}</small>}
    </div>
  );
}

const RESOLUTIONS = ['2160p', '1080p', '720p', '576p', '480p'];

// Ladder orders the allowed resolutions, best first.
function Ladder({ path, label, hint }) {
  const { value, onChange, changed } = useSetting(path);
  const list = value || [];
  const move = (i, by) => { const l = [...list]; [l[i], l[i + by]] = [l[i + by], l[i]]; onChange(l); };
  const rest = RESOLUTIONS.filter((r) => !list.includes(r));
  return (
    <div class="field" role="group" aria-label={label}>
      <Label changed={changed}>{label}</Label>
      <ol class="ladder">
        {list.map((r, i) => (
          <li key={r}>
            <b>{r}</b><span class="grow small">{i === 0 ? 'First choice' : i === 1 ? 'If that does not exist' : 'After that'}</span>
            <button type="button" class="icon plain" disabled={i === 0} aria-label={`Move ${r} up`} onClick={() => move(i, -1)}><Icon name="up" size={16} /></button>
            <button type="button" class="icon plain" disabled={i === list.length - 1} aria-label={`Move ${r} down`} onClick={() => move(i, 1)}><Icon name="down" size={16} /></button>
            <button type="button" class="icon plain" aria-label={`Do not allow ${r}`} onClick={() => onChange(list.filter((x) => x !== r))}><Icon name="x" size={16} /></button>
          </li>
        ))}
      </ol>
      {rest.length > 0 && (
        <div class="tags">{rest.map((r) => <button key={r} type="button" class="add" onClick={() => onChange([...list, r])}><Icon name="plus" size={14} />{r}</button>)}</div>
      )}
      {hint && <small class="muted">{hint}</small>}
    </div>
  );
}

function Events({ path }) {
  const { value, onChange, changed } = useSetting(path);
  const v = value || [];
  return (
    <div class="field wide">
      <Label changed={changed}>Send for</Label>
      <div class="checks-inline">
        {eventKinds.map(([k, l]) => <Check key={k} label={l} checked={v.includes(k)} onChange={(on) => onChange(on ? [...v, k] : v.filter((x) => x !== k))} />)}
      </div>
      <small class="muted">Nothing ticked means everything.</small>
    </div>
  );
}

const eventKinds = [
  ['requested', 'Requested'], ['approved', 'Approved'], ['declined', 'Declined'], ['withdrawn', 'Withdrawn'], ['grabbed', 'Download started'],
  ['imported', 'Ready to watch'], ['failed', 'Failed'], ['removed', 'Torrent gone'], ['subtitle', 'Subtitle added'], ['deleted', 'Removed from library'],
  ['upgraded', 'Better version'], ['broken', 'Something breaks, and works again'],
  ['problem', 'Problem reported'], ['answered', 'Problem answered'],
];

// RunTest saves first, because the server tests what is saved, then lists
// each check with its result.
function RunTest({ label, run }) {
  const { dirty, save } = useContext(Draft);
  const [res, setRes] = useState(null);
  const [busy, setBusy] = useState(false);
  const go = async () => {
    setBusy(true);
    setRes(null);
    try { if (dirty) await save(); setRes(await run()); } catch (e) { setRes({ ok: false, message: e.message }); }
    setBusy(false);
  };
  return (
    <div class="test wide">
      <button type="button" disabled={busy} onClick={go}>{busy ? 'Working…' : dirty ? `Save and ${label[0].toLowerCase()}${label.slice(1)}` : label}</button>
      {res && (
        <ul class="steps" role="status">
          {(res.steps || [{ name: res.ok ? 'Works' : 'Failed', status: res.ok ? 'ok' : 'fail', detail: res.message }]).map((x, i) => (
            <li key={i} class={x.status}><Icon name={{ ok: 'check', warn: 'warn', fail: 'x' }[x.status] || 'info'} /><span class="wrap"><strong>{x.name}</strong> {x.detail}</span></li>
          ))}
        </ul>
      )}
    </div>
  );
}
const Test = ({ service, label = 'Test' }) => <RunTest label={label} run={() => api.post(`/settings/test/${service}`)} />;
const NotifyTest = ({ body, label }) => (
  <RunTest label={label} run={async () => { await api.post('/notify/test', body); return { ok: true, message: 'Sent. Check your inbox or channel.' }; }} />
);

const Group = ({ title, children }) => <fieldset>{title && <legend>{title}</legend>}<div class="fields">{children}</div></fieldset>;
const gb = (mb) => (mb ? `${+(mb / 1000).toFixed(1)} GB` : 'no limit');

// ---------------------------------------------------------------- sections

function Quality() {
  const { s } = useContext(Draft);
  const p = s.profile;
  return (
    <>
      <Group title="Resolution">
        <Ladder path="profile.resolutions" label="Movie resolutions, best first" hint="Anything not listed is rejected." />
        <Ladder path="profile.tvResolutions" label="Series resolutions, best first" hint="Empty uses the movie list." />
      </Group>
      <Group title="Size">
        <Field path="profile.movieMinMB" label="Movie, at least" type="number" unit="MB" hint={gb(p.movieMinMB)} />
        <Field path="profile.movieMaxMB" label="Movie, at most" type="number" unit="MB" hint={gb(p.movieMaxMB)} />
        <Field path="profile.episodeMinMB" label="Episode, at least" type="number" unit="MB" hint={gb(p.episodeMinMB)} />
        <Field path="profile.episodeMaxMB" label="Episode, at most" type="number" unit="MB" hint={gb(p.episodeMaxMB)} />
      </Group>
      <Group title="Language">
        <Tags path="profile.languages" label="Accepted languages" placeholder="nl" hint="ISO codes such as en or nl, original for the language a title was made in, and multi for several audio tracks. Dubs in other languages are rejected. Releases that name no language are always accepted; empty accepts everything." />
      </Group>
      <Group title="Better versions">
        <Toggle path="profile.upgrades" label="Replace files when a better release appears" hint="For everything monitored that is below the quality you choose here, also what you have now. Two downloads at a time; the old file stays until the new one is in." />
        {p.upgrades && <Select path="profile.upgradeUntil" label="Until a file is" options={[['webdl', 'Your first resolution, from WEB-DL or better'], ['any', 'Your first resolution, from any source'], ['bluray', 'Your first resolution, from Blu-ray'], ['remux', 'Your first resolution, as a remux']]} />}
      </Group>
      <Group title="Taste">
        <Field path="profile.minSeeders" label="Minimum seeders" type="number" />
        <Toggle path="profile.preferX265" label="Prefer x265/HEVC" hint="Smaller files" />
        <Tags path="profile.preferredWords" label="Preferred words" hint="Each match in a release name raises its score." />
        <Tags path="profile.blockedWords" label="Blocked words" hint="A release with any of these is rejected." />
      </Group>
      <Group title="Timing">
        <Toggle path="profile.waitForDigital" label="Wait for the digital release before searching movies" />
        <Field path="profile.digitalFallbackDays" label="Without a known digital date, wait after the cinema release" type="number" unit="days" />
        <Field path="searchIntervalMinutes" label="Search for missing items every" type="number" unit="minutes" />
        <Field path="feedIntervalMinutes" label="Look at the indexers' newest releases every" type="number" unit="minutes" hint="Finds new episodes sooner, with one request per indexer. 0 = off, otherwise at least 10." />
      </Group>
    </>
  );
}

function Indexers() {
  const { s, set } = useContext(Draft);
  const torznab = s.indexers.torznab || [];
  return (
    <>
      {[['yts', 'YTS', 'Movies'], ['eztv', 'EZTV', 'Series'], ['tpb', 'The Pirate Bay', 'Through apibay'], ['limetorrents', 'LimeTorrents', '']].map(([k, l, h]) => (
        <Group key={k}>
          <Toggle path={`indexers.${k}.enabled`} label={l} hint={h} />
          <Field path={`indexers.${k}.baseUrl`} label="Base URL" />
        </Group>
      ))}
      <h3>Torznab (Jackett / Prowlarr)</h3>
      <p class="muted">1337x, ExtraTorrent and RuTracker sit behind a Cloudflare challenge, so seer can't search them directly. Add them here through Jackett or Prowlarr.</p>
      {torznab.map((t, i) => (
        <Group key={i}>
          <Toggle path={`indexers.torznab.${i}.enabled`} label={t.name || 'New feed'} />
          <Field path={`indexers.torznab.${i}.name`} label="Name" />
          <Field path={`indexers.torznab.${i}.url`} label="Torznab URL" />
          <Field path={`indexers.torznab.${i}.apiKey`} label="API key" type="password" />
          <div class="wide"><button type="button" class="danger" onClick={() => set('indexers.torznab', torznab.filter((_, j) => j !== i))}><Icon name="trash" size={16} />Remove feed</button></div>
        </Group>
      ))}
      <div class="actions">
        <button type="button" onClick={() => set('indexers.torznab', [...torznab, { name: '', url: '', apiKey: '', enabled: true }])}><Icon name="plus" size={16} />Add Torznab feed</button>
        <a class="button" href="#/system">Indexer health</a>
      </div>
      <Test service="indexers" label="Test indexers" />
    </>
  );
}

// pathHint explains an empty save path field using what qBittorrent reports.
const pathHint = (p, cat) => p
  ? `Empty uses the "${cat}" category's folder in qBittorrent (shown greyed, as qBittorrent sees it). Recommended.`
  : `Empty uses the "${cat}" category's folder in qBittorrent (recommended). Couldn't read it from qBittorrent; it is created on the first download.`;

function QBittorrent() {
  const { s } = useContext(Draft);
  const { data: folders } = useFetch('/qbittorrent/paths');
  return (
    <>
      <Group title="Connection">
        <Field path="qbittorrent.url" label="URL" placeholder="http://qbittorrent:8888" />
        <Field path="qbittorrent.username" label="Username" />
        <Field path="qbittorrent.password" label="Password" type="password" />
        <Test service="qbittorrent" />
      </Group>
      <Group title="Categories and folders">
        <Field path="qbittorrent.movieCategory" label="Movie category" />
        <Field path="qbittorrent.tvCategory" label="Series category" />
        <Field path="paths.moviesSavePath" label="Movies download folder" placeholder={folders?.movies || ''} hint={pathHint(folders?.movies, s.qbittorrent.movieCategory)} />
        <Field path="paths.tvSavePath" label="Series download folder" placeholder={folders?.tv || ''} hint={pathHint(folders?.tv, s.qbittorrent.tvCategory)} />
      </Group>
    </>
  );
}

function Import() {
  return (
    <>
      <Group title="Library folders">
        <Field path="paths.moviesLibrary" label="Movies library" placeholder="/data/Movies" />
        <Field path="paths.tvLibrary" label="Series library" placeholder="/data/Series" />
      </Group>
      <Group title="Different paths per app">
        <Field path="paths.downloadMap.from" label="qBittorrent path prefix" hint="Only if qBittorrent mounts downloads at another path" />
        <Field path="paths.downloadMap.to" label="…is here for seer" />
        <Field path="paths.jellyfinMap.from" label="seer path prefix" placeholder="/data" />
        <Field path="paths.jellyfinMap.to" label="…is here for Jellyfin" placeholder="/media" />
      </Group>
      <Group title="After a download">
        <Toggle path="import.renameFiles" label="Rename files" hint="Off keeps the release file name" />
        <Toggle path="import.removeAfterImport" label="Remove torrent and its data after import" />
        <Field path="import.strikeLimit" label="Replace a stalled or unimportable download after" type="number" unit="strikes" hint="Checked every 5 minutes" />
        <Field path="import.minFreeGB" label="Keep free on the disk" type="number" unit="GB" hint="A download that would go below this waits until there is space. 0 = no limit." />
        <Tags path="import.blockedExtensions" label="Blocked file extensions" placeholder=".exe" hint="A torrent containing any of these is removed and blocklisted." />
      </Group>
      <Test service="library" label="Test folders" />
    </>
  );
}

function General() {
  return (
    <>
      <Group title="Address">
        <Field path="notify.seerUrl" label="Public URL" placeholder="https://seer.example.com" hint="How people reach seer. Emails and webhooks link here; empty leaves the links out." />
      </Group>
      {can('admin') && <Group title="Backup"><Backup /></Group>}
    </>
  );
}

function Jellyfin() {
  const sync = () => api.post('/jellyfin/sync').then(() => toast('Jellyfin import started.'), (e) => toast(e.message, true));
  return (
    <Group title="Connection">
      <Field path="jellyfin.url" label="URL" placeholder="http://jellyfin:8096" />
      <Field path="jellyfin.apiKey" label="API key" type="password" hint="Dashboard → API Keys" />
      <Field path="jellyfin.publicUrl" label="Public URL for links" placeholder="https://jellyfin.example.com" hint="What your browser uses; empty = same as URL" />
      <Test service="jellyfin" />
      <div class="wide"><button type="button" onClick={sync}><Icon name="refresh" size={16} />Import library now</button></div>
    </Group>
  );
}

function Subtitles() {
  return (
    <>
      <Group title="What you want">
        <Toggle path="subtitles.enabled" label="Find subtitles after import" hint="Only close matches are added by themselves: 90% for episodes, 80% for movies" />
        <Toggle path="subtitles.preferNonHI" label="Prefer subtitles without hearing-impaired cues" hint="And strip them from downloads" />
        <Toggle path="subtitles.upgrade" label="Replace subtitles when a better match appears" hint="Only subtitles seer picked itself, in the first two weeks" />
        <Tags path="subtitles.languages" label="Languages" placeholder="en" hint="ISO codes, e.g. en or nl. A subtitle track inside the video counts; the sites below are only the fallback." />
      </Group>
      <Group title="Sites without an account">
        <Toggle path="subtitles.subVault" label="SubVault" hint="Series, from Addic7ed and SuperSubtitles. Formerly called Gestdown." />
        <Toggle path="subtitles.yify" label="YIFY Subtitles" hint="Movies, from yifysubtitles.ch" />
      </Group>
      <Group title="OpenSubtitles.com">
        <Field path="subtitles.openSubtitlesApiKey" label="API key" type="password" hint="Movies and series. Create one at opensubtitles.com → Profile → API consumers." />
        <Field path="subtitles.openSubtitlesUsername" label="Username (optional)" hint="Signing in raises your daily download limit. Without an account it is about 5 a day." />
        <Field path="subtitles.openSubtitlesPassword" label="Password (optional)" type="password" />
      </Group>
      <Test service="subtitles" label="Test subtitles" />
    </>
  );
}

function TMDB() {
  return (
    <Group title="Connection">
      <Field path="tmdb.apiKey" label="API key or read access token" type="password" hint="Free at themoviedb.org → Settings → API" />
      <Field path="tmdb.language" label="Language" placeholder="en-US" />
      <Field path="tmdb.region" label="Region" placeholder="NL" hint="For streaming providers and release dates" />
      <Test service="tmdb" />
    </Group>
  );
}

function UsersSection() {
  const { value, onChange, changed } = useSetting('users.defaultPermissions');
  const v = value || [];
  return (
    <>
      <p>Everyone signs in with their Jellyfin account. Set what each person may do on the <a href="#/users">Users</a> page.</p>
      <Group title="New users">
        <div class="field wide">
          <Label changed={changed}>New users can</Label>
          <div class="checks-inline">
            {[['request', 'Request'], ['auto_approve', 'Auto-approve'], ['manage_requests', 'Manage requests'], ['manage_library', 'Manage library'], ['manage_downloads', 'Manage downloads']].map(([k, l]) => (
              <Check key={k} label={l} checked={v.includes(k)} onChange={(on) => onChange(on ? [...v, k] : v.filter((x) => x !== k))} />
            ))}
          </div>
        </div>
        <Tags path="users.allowed" label="Only these Jellyfin users may sign in" placeholder="User name" hint="Empty lets every Jellyfin user in. Jellyfin admins can always sign in." />
      </Group>
      <Group title="Limits">
        <Field path="users.weeklyLimit" label="Requests per user per week" type="number" hint="0 = no limit. People who can manage requests have no limit." />
      </Group>
    </>
  );
}

function Email() {
  const [testTo, setTestTo] = useState('');
  return (
    <>
      <Toggle path="notify.email.enabled" label="Enable email notifications" />
      <Group title="Mail server">
        <Field path="notify.email.host" label="Host" placeholder="smtp.example.com" />
        <Field path="notify.email.port" label="Port" type="number" hint="25, 465 or 587" />
        <Field path="notify.email.username" label="Username" />
        <Field path="notify.email.password" label="Password" type="password" />
        <Toggle path="notify.email.smtps" label="SMTPS" hint="TLS from the start, usually port 465; off uses STARTTLS" />
        <Toggle path="notify.email.insecureSkipVerify" label="Ignore certificate errors" hint="Not recommended" />
        <Field path="notify.email.from" label="From address" placeholder="seer <noreply@example.com>" hint="Use an address your mail server lets you send from." />
      </Group>
      <p>Who gets which email is set per person: on <a href="#/profile">your own settings</a>, or for others on the <a href="#/users">Users</a> page.</p>
      <Group title="Try it">
        <label class="field"><Label>Send the test email to</Label><input type="email" value={testTo} placeholder="you@example.com" onInput={(e) => setTestTo(e.currentTarget.value)} /></label>
        <NotifyTest label="Send test email" body={{ kind: 'email', to: testTo }} />
      </Group>
    </>
  );
}

function Webhooks() {
  const { s, set } = useContext(Draft);
  const hooks = s.notify?.webhooks || [];
  const urls = { discord: 'https://discord.com/api/webhooks/…', ntfy: 'https://ntfy.sh/your-topic', gotify: 'https://gotify.example.com/message' };
  return (
    <>
      {hooks.map((h, i) => (
        <Group key={i} title={h.name || 'New webhook'}>
          <Field path={`notify.webhooks.${i}.name`} label="Name" />
          <Select path={`notify.webhooks.${i}.format`} label="Format" options={[['json', 'JSON'], ['discord', 'Discord'], ['ntfy', 'ntfy'], ['gotify', 'Gotify']]} />
          <Field path={`notify.webhooks.${i}.url`} label="URL" placeholder={urls[h.format] || 'https://…'} />
          {(h.format === 'ntfy' || h.format === 'gotify') && (
            <Field path={`notify.webhooks.${i}.token`} label={h.format === 'gotify' ? 'App token' : 'Access token (optional)'} type="password" />
          )}
          <Events path={`notify.webhooks.${i}.events`} />
          <NotifyTest label="Send test" body={{ kind: 'webhook', index: i }} />
          <div class="wide"><button type="button" class="danger" onClick={() => set('notify.webhooks', hooks.filter((_, j) => j !== i))}><Icon name="trash" size={16} />Remove webhook</button></div>
        </Group>
      ))}
      <button type="button" onClick={() => set('notify.webhooks', [...hooks, { name: '', url: '', format: 'discord', events: [] }])}><Icon name="plus" size={16} />Add webhook</button>
    </>
  );
}

// The import uses the saved quality settings, not the draft.
function Arr() {
  const { saved } = useContext(Draft);
  const { resolutions, tvResolutions } = saved.profile;
  return <ArrImport defaults={{ movie: resolutions, tv: tvResolutions?.length ? tvResolutions : resolutions }} />;
}

const bodies = { general: General, quality: Quality, indexers: Indexers, qbittorrent: QBittorrent, import: Import, jellyfin: Jellyfin, arr: Arr, subtitles: Subtitles, tmdb: TMDB, users: UsersSection, email: Email, webhooks: Webhooks };

// ---------------------------------------------------------------- short version

// Choice is a select inside a sentence. A value set elsewhere that isn't one
// of the options is added, so it is shown rather than replaced.
function Choice({ label, value, options, onChange }) {
  const list = options.some(([v]) => same(v, value)) ? options : [[value, String(value)], ...options];
  const i = list.findIndex(([v]) => same(v, value));
  return (
    <select aria-label={label} value={i} onChange={(e) => onChange(list[Number(e.currentTarget.value)][0])}>
      {list.map(([, l], j) => <option key={j} value={j}>{l}</option>)}
    </select>
  );
}

const languages = { en: 'English', nl: 'Dutch', de: 'German', fr: 'French', es: 'Spanish', it: 'Italian' };
const named = (l) => l.map((x) => languages[x] || x).join(' and ');

function Short({ system }) {
  const { s, set } = useContext(Draft);
  const p = s.profile;
  const movies = p.resolutions || [];
  const tv = p.tvResolutions || [];
  const lang = s.subtitles.languages || [];
  const size = (mb, list) => (list.includes(mb) ? list : [...list, mb].sort((a, b) => (a || Infinity) - (b || Infinity))).map((x) => [x, gb(x)]);
  const first = (path, list) => (v) => set(path, [v, ...list.filter((x) => x !== v)]);
  const res = RESOLUTIONS.slice(0, 3).map((r) => [r, r]);
  const second = movies.slice(1);
  const ix = system?.indexers || [];
  const failing = ix.filter((x) => x.status === 'failing');
  const on = (s.notify?.webhooks || []).length;
  const checks = Object.fromEntries((system?.checks || []).map((c) => [c.name, c]));
  const badDisk = (system?.disks || []).find((d) => d.error);
  const line = (name) => { const c = checks[name]; return c ? [c.ok, c.problem || c.detail] : [null, 'Checking…']; };
  // ok is null for what is off or was never tested.
  const connections = [
    ['Indexers', 'indexers', system && ix.length ? !failing.length : null, !system ? 'Checking…' : failing.length ? `${failing.map((x) => x.name).join(', ')} failing: ${failing[0].lastError}` : `${ix.length} in use`],
    ['qBittorrent', 'qbittorrent', ...line('qBittorrent')],
    ['Jellyfin', 'jellyfin', ...line('Jellyfin')],
    ['TMDB', 'tmdb', ...line('TMDB')],
    ['Subtitles', 'subtitles', ...(s.subtitles.enabled ? line('Subtitles') : [null, 'Off'])],
    ['Folders', 'import', system ? !badDisk : null, badDisk ? `${badDisk.path}: ${badDisk.error}` : `${s.paths.moviesLibrary || 'no movies folder'}, ${s.paths.tvLibrary || 'no series folder'}`],
    ['Public URL', 'general', null, s.notify?.seerUrl || 'Not set, so emails have no links'],
    ['Email', 'email', null, s.notify?.email?.enabled ? `On, through ${s.notify.email.host || 'no server yet'}` : 'Off'],
    ['Webhooks', 'webhooks', null, on ? `${on} set up` : 'None'],
    ['New users', 'users', null, s.users?.weeklyLimit ? `${s.users.weeklyLimit} requests a week` : 'No weekly limit'],
  ];
  return (
    <>
      <div class="page-head">
        <h1>What seer<br />does for you</h1>
        <a class="button" href="#/settings/quality"><Icon name="settings" size={16} />Show every setting</a>
      </div>
      <div class="split settings-short">
        <div class="sentences">
          <p>Get movies in <Choice label="First choice for movies" value={movies[0] ?? 'nothing'} options={res} onChange={first('profile.resolutions', movies)} />, or{' '}
            <Choice label="Second choice for movies" value={second} onChange={(v) => set('profile.resolutions', [movies[0], ...v].filter(Boolean))}
              options={[...(second.length > 1 ? [[second, second.join(', then ')]] : []), ...RESOLUTIONS.slice(0, 3).filter((r) => r !== movies[0]).map((r) => [[r], r]), [[], 'nothing else']]} />{' '}
            if that does not exist. Keep them under <Choice label="Largest movie" value={p.movieMaxMB} options={size(p.movieMaxMB, [15000, 30000, 50000, 100000])} onChange={(v) => set('profile.movieMaxMB', v)} /> and prefer{' '}
            <Choice label="Preferred format" value={!!p.preferX265} options={[[true, 'smaller files'], [false, 'no format']]} onChange={(v) => set('profile.preferX265', v)} />.</p>
          <p>Get series in <Choice label="First choice for series" value={tv[0] ?? 'the same order'} options={res} onChange={first('profile.tvResolutions', tv)} />{tv.length > 1 ? `, then ${tv.slice(1).join(', then ')}` : ''}, at most{' '}
            <Choice label="Largest episode" value={p.episodeMaxMB} options={size(p.episodeMaxMB, [2000, 3000, 6000, 10000])} onChange={(v) => set('profile.episodeMaxMB', v)} /> an episode.</p>
          <p>Look for movies <Choice label="When to start looking" value={!!p.waitForDigital} options={[[true, 'after the digital release'], [false, 'right away']]} onChange={(v) => set('profile.waitForDigital', v)} />. Replace a stuck download after{' '}
            <Choice label="Checks before replacing" value={s.import.strikeLimit} onChange={(v) => set('import.strikeLimit', v)}
              options={[...new Set([2, 3, 6, 12, s.import.strikeLimit])].filter(Boolean).sort((a, b) => a - b).map((n) => [n, `${n} checks`]).concat([[0, 'no number of checks']])} />.</p>
          <p><Choice label="Subtitles" value={!!s.subtitles.enabled} options={[[true, 'Find subtitles'], [false, 'Leave subtitles alone']]} onChange={(v) => set('subtitles.enabled', v)} />
            {s.subtitles.enabled && <> in <Choice label="Subtitle languages" value={lang} onChange={(v) => set('subtitles.languages', v)}
              options={[...[['en'], ['nl'], ['en', 'nl']].filter((l) => !same(l, lang)), lang].filter((l) => l.length).map((l) => [l, named(l)])} /></>}.</p>
        </div>
        <div>
          <h2>Connections</h2>
          {connections.map(([name, key, ok, text]) => (
            <a key={key} class={`connection ${ok === false ? 'bad' : ''}`} href={`#/settings/${key}`}>
              <Icon name={ok === null ? 'minus' : ok ? 'check' : 'warn'} size={22} /><span class="grow"><strong>{name}</strong><span class="small wrap">{text}</span></span><Icon name="right" />
            </a>
          ))}
        </div>
      </div>
    </>
  );
}

// ---------------------------------------------------------------- page

function Every({ section, system }) {
  const [find, setFind] = useState('');
  const q = find.trim().toLowerCase();
  const cur = SECTIONS.find((x) => x.key === section) || SECTIONS[0];
  const Body = bodies[cur.key];
  const hits = SECTIONS.map((x) => ({ ...x, found: q ? x.terms.filter((t) => t.toLowerCase().includes(q)) : [], named: x.label.toLowerCase().includes(q) }))
    .filter((x) => !q || x.named || x.found.length);
  const problem = (x) => (x.key === 'indexers' ? (system?.indexers || []).some((i) => i.status === 'failing') : system?.checks?.some((c) => c.name === x.check && !c.ok));
  return (
    <>
      <div class="page-head">
        <h1>Every setting</h1>
        <a class="button" href="#/settings"><Icon name="left" size={16} />Short version</a>
      </div>
      <div class="every">
        <div class="every-nav">
          <input type="search" aria-label="Find a setting" placeholder="Find a setting" value={find} onInput={(e) => setFind(e.currentTarget.value)}
            onKeyDown={(e) => { if (e.key === 'Enter' && hits.length) location.hash = `#/settings/${hits[0].key}`; }} />
          <select class="every-select" aria-label="Section" value={cur.key} onChange={(e) => { location.hash = `#/settings/${e.currentTarget.value}`; }}>
            {SECTIONS.map((x) => <option key={x.key} value={x.key}>{x.label}</option>)}
          </select>
          <nav aria-label="Sections" class={q ? 'finding' : ''}>
            {hits.map((x) => (
              <a key={x.key} href={`#/settings/${x.key}`} class={x.key === cur.key ? 'on' : ''} aria-current={x.key === cur.key ? 'true' : undefined}>
                <span class="grow"><strong>{x.label}</strong><span class="small">{x.found.length ? x.found.slice(0, 3).join(', ') : x.about}</span></span>
                {problem(x) && <Icon name="warn" />}
              </a>
            ))}
            {!hits.length && <p class="muted">No setting is called that.</p>}
          </nav>
        </div>
        <div class="every-body" key={cur.key}>
          <h2>{cur.label}</h2>
          <Body />
        </div>
      </div>
    </>
  );
}

export function Settings({ section }) {
  const [s, setS] = useState(null);
  const [saved, setSaved] = useState(null);
  const [err, setErr] = useState(null);
  const [busy, setBusy] = useState(false);
  const { data: system, reload } = useFetch('/system', 30000);
  const load = (x) => { setS(x); setSaved(x); };
  useEffect(() => { api.get('/settings').then(load, setErr); }, []);
  const dirty = !!s && !same(s, saved);
  // Saving sends every setting, so don't start from what they were before you
  // left this tab. Never touches what you are changing.
  const editing = useRef();
  editing.current = dirty || busy;
  useRefresh((returned) => {
    if (returned && s && !editing.current) api.get('/settings').then((x) => { if (!editing.current) load(x); }, () => {});
  });

  // Closing the tab with unsaved changes asks first.
  useEffect(() => {
    if (!dirty) return;
    const on = (e) => e.preventDefault();
    addEventListener('beforeunload', on);
    return () => removeEventListener('beforeunload', on);
  }, [dirty]);

  const set = (path, v) => {
    const next = structuredClone(s);
    const keys = path.split('.');
    let o = next;
    keys.slice(0, -1).forEach((k) => (o = o[k] ??= {}));
    o[keys.at(-1)] = v;
    setS(next);
  };
  const save = async () => { load(await api.put('/settings', s)); reload(); };
  const submit = async () => {
    setErr(null); setBusy(true);
    try { await save(); toast('Settings saved.'); } catch (e) { setErr(e); }
    setBusy(false);
  };
  useCommands([dirty && { label: 'Save settings', icon: 'check', run: submit }, dirty && { label: 'Undo changes to settings', icon: 'x', run: () => setS(saved) }]);

  if (!s) return err ? <Error error={err} /> : <Skeleton kind="rows" />;
  return (
    <Draft.Provider value={{ s, saved, set, save, dirty }}>
      <section class="settings">
        {section ? <Every section={section} system={system} /> : <Short system={system} />}
        <Error error={err} />
        {dirty && (
          <div class="savebar" role="region" aria-label="Unsaved changes">
            <span class="grow">You have unsaved changes.</span>
            <button type="button" onClick={() => { setS(saved); setErr(null); }}>Undo</button>
            <button type="button" class="primary" disabled={busy} onClick={submit}>{busy ? 'Saving…' : 'Save'}</button>
          </div>
        )}
      </section>
    </Draft.Provider>
  );
}
