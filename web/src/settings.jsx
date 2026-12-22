// Settings: an overview of how everything is doing, and a page per section
// (#/settings/{section}) that opens with a sentence about what it does now.
// They edit one draft, saved from one bar.
import { createContext } from 'preact';
import { useContext, useEffect, useRef, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { useFetch, useRefresh } from './hooks.js';
import { Check, Error, SaveBar, Skeleton } from './components.jsx';
import { useCommands } from './commands.js';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { ArrImport } from './arr.jsx';
import { Backup } from './backup.jsx';
import { SECTIONS } from './settings-sections.js';
import { allLanguages } from './subtitle.jsx';
import { languageName } from './format.js';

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

// SizeField is typed in GB per hour and kept in MB. about says what that comes
// to for one title: [minutes, 'a movie of two hours'].
function SizeField({ path, label, about: [minutes, what] }) {
  const { value, onChange, changed } = useSetting(path);
  const [text, setText] = useState(null); // what you are typing, else null
  return (
    <label class="field">
      <Label changed={changed}>{label}</Label>
      <span class="with-unit">
        <input type="number" min={0} step="any" inputmode="decimal" autocomplete="off" value={text ?? (value || 0) / 1000}
          onInput={(e) => { setText(e.currentTarget.value); onChange(Math.round(Number(e.currentTarget.value) * 1000)); }} onBlur={() => setText(null)} />
        <span class="unit">GB per hour</span>
      </span>
      <small class="muted">{value ? `${gb(value * minutes / 60)} for ${what}` : 'No limit'}</small>
    </label>
  );
}

// What a resolution needs compared to 1080p, as goodRatio in internal/release.
const goodRatio = { '2160p': 3, '1080p': 1, '720p': 0.5, '576p': 0.25, '480p': 0.25 };

// GoodSize is one slider for every resolution. It is kept as the size of 1080p.
function GoodSize() {
  const { s } = useContext(Draft);
  const { value, onChange, changed } = useSetting('profile.goodMBPerHour');
  const mb = value || 0;
  const used = [...(s.profile.resolutions || []), ...(s.profile.tvResolutions || [])];
  const text = mb ? `1080p from ${gb(mb)} per hour` : 'Off';
  return (
    <div class="wide good-size">
      <label class="field">
        <Label changed={changed}>How big a release should be</Label>
        <input type="range" min={0} max={Math.max(10000, mb)} step={500} value={mb} aria-valuetext={text} onInput={(e) => onChange(Number(e.currentTarget.value))} />
        <span class="ends muted small" aria-hidden="true"><span>Off</span><span>Bigger files</span></span>
      </label>
      {mb > 0 ? (
        <dl class="info-list">
          {RESOLUTIONS.filter((r) => used.includes(r)).map((r) => (
            <div key={r}><dt>{r}</dt><dd>{gb2(mb * goodRatio[r])} per hour<span class="muted small block">{gb(mb * goodRatio[r] * 2)} for a movie of 2 hours</span></dd></div>
          ))}
        </dl>
      ) : <p class="muted">The size of a release doesn't change its score.</p>}
      {mb > 0 && <p class="muted small">A smaller release loses up to 200 points, so a better one goes first. It is not rejected. x265 and AV1 need 40% less.</p>}
    </div>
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

// Languages picks languages by name; the settings keep their codes.
function Languages({ path, label, hint, special = {} }) {
  const { value, onChange, changed } = useSetting(path);
  const list = value || [];
  const name = (l) => special[l] || languageName(l);
  const rest = [...Object.keys(special), ...[...allLanguages].sort((a, b) => name(a).localeCompare(name(b)))].filter((l) => !list.includes(l));
  return (
    <div class="field wide">
      <Label changed={changed}>{label}</Label>
      <div class="tags">
        {list.map((l) => <button key={l} type="button" aria-label={`Remove ${name(l)}`} title={`Remove ${name(l)}`} onClick={() => onChange(list.filter((x) => x !== l))}>{name(l)}<Icon name="x" size={14} /></button>)}
        <select aria-label={`Add to ${label}`} value="" onChange={(e) => e.currentTarget.value && onChange([...list, e.currentTarget.value])}>
          <option value="">Add a language</option>
          {rest.map((l) => <option key={l} value={l}>{name(l)}</option>)}
        </select>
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
  ['imported', 'Ready'], ['failed', 'Failed'], ['removed', 'Torrent gone'], ['subtitle', 'Subtitle added'], ['deleted', 'Removed'],
  ['upgraded', 'New version'], ['broken', 'Something breaks, and works again'],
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
const gb2 = (mb) => `${+(mb / 1000).toFixed(2)} GB`;
const gb = (mb) => `${+(mb / 1000).toFixed(1)} GB`;

// ---------------------------------------------------------------- sections

function Quality() {
  const { s } = useContext(Draft);
  return (
    <>
      <Group title="Resolution">
        <Ladder path="profile.resolutions" label="Movie resolutions, best first" hint="Anything not listed is rejected." />
        <Ladder path="profile.tvResolutions" label="Series resolutions, best first" hint="Empty uses the movie list." />
      </Group>
      <Group title="Size">
        <SizeField path="profile.movieMinMBPerHour" label="Movies, at least" about={[120, 'a movie of 2 hours']} />
        <SizeField path="profile.movieMaxMBPerHour" label="Movies, at most" about={[120, 'a movie of 2 hours']} />
        <SizeField path="profile.episodeMinMBPerHour" label="Series, at least" about={[45, 'an episode of 45 minutes']} />
        <SizeField path="profile.episodeMaxMBPerHour" label="Series, at most" about={[45, 'an episode of 45 minutes']} />
      </Group>
      <Group title="Good size">
        <GoodSize />
      </Group>
      <Group title="Language">
        <Languages path="profile.languages" label="Accepted languages" special={{ original: 'Original language', multi: 'Several audio tracks' }} hint="Dubs in other languages are rejected. Releases that name no language are always accepted; empty accepts everything." />
      </Group>
      <Group title="Better versions">
        <Toggle path="profile.upgrades" label="Replace files when a better release appears" hint="For everything with auto-download on that is below the quality you choose here, also what you have now. Two downloads at a time; the old file stays until the new one is in." />
        {s.profile?.upgrades && <Select path="profile.upgradeUntil" label="Until a file is" options={[['webdl', 'Your first resolution, from WEB-DL or better'], ['any', 'Your first resolution, from any source'], ['bluray', 'Your first resolution, from Blu-ray'], ['remux', 'Your first resolution, as a remux']]} />}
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
        <Field path="searchIntervalMinutes" label="Search for missing titles every" type="number" unit="minutes" />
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
        <Toggle path="import.renameFiles" label="Rename files" hint="Off keeps the release's file name. With several versions of a movie, its title always comes first, so Jellyfin shows them as one." />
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
        <Languages path="subtitles.languages" label="Languages" hint="A subtitle track inside the video counts; the sites below are only the fallback." />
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
            {[['request', 'Request'], ['auto_approve', 'Auto-approve'], ['manage_requests', 'Manage requests'], ['manage_library', 'Manage library'], ['manage_downloads', 'Manage downloads'], ['manage_settings', 'Manage settings'], ['manage_users', 'Manage users']].map(([k, l]) => (
              <Check key={k} label={l} checked={v.includes(k)} onChange={(on) => onChange(on ? [...v, k] : v.filter((x) => x !== k))} />
            ))}
          </div>
          {v.some((x) => ['manage_settings', 'manage_users'].includes(x)) && <small class="warn"><Icon name="warn" size={16} />Everyone who signs in for the first time can then change {v.includes('manage_users') ? 'who may do what' : 'these settings'}.</small>}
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

// ---------------------------------------------------------------- what a section does now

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

const listed = new Intl.ListFormat('en-GB');
const named = (l) => listed.format(l.map(languageName));
const count = (n, one) => `${n || 'no'} ${one}${n === 1 ? '' : 's'}`;

function QualitySummary() {
  const { s, set } = useContext(Draft);
  const p = s.profile;
  const movies = p.resolutions || [];
  const tv = p.tvResolutions || [];
  const size = (mb, list) => (list.includes(mb) ? list : [...list, mb].sort((a, b) => (a || Infinity) - (b || Infinity))).map((x) => [x, x ? `at most ${gb(x)} per hour` : 'no size limit']);
  const first = (path, list) => (v) => set(path, [v, ...list.filter((x) => x !== v)]);
  const res = RESOLUTIONS.slice(0, 3).map((r) => [r, r]);
  const second = movies.slice(1);
  return (
    <>
      <p>seer gets movies in <Choice label="First choice for movies" value={movies[0] ?? 'nothing'} options={res} onChange={first('profile.resolutions', movies)} />, or{' '}
        <Choice label="Second choice for movies" value={second} onChange={(v) => set('profile.resolutions', [movies[0], ...v].filter(Boolean))}
          options={[...(second.length > 1 ? [[second, second.join(', then ')]] : []), ...RESOLUTIONS.slice(0, 3).filter((r) => r !== movies[0]).map((r) => [[r], r]), [[], 'nothing else']]} />{' '}
        if that does not exist, with <Choice label="Largest movie" value={p.movieMaxMBPerHour} options={size(p.movieMaxMBPerHour, [5000, 10000, 25000, 50000, 0])} onChange={(v) => set('profile.movieMaxMBPerHour', v)} />.
        It looks for them <Choice label="When to start looking" value={!!p.waitForDigital} options={[[true, 'after the digital release'], [false, 'right away']]} onChange={(v) => set('profile.waitForDigital', v)} />.</p>
      <p>It gets series in <Choice label="First choice for series" value={tv[0] ?? 'the same order'} options={res} onChange={first('profile.tvResolutions', tv)} />{tv.length > 1 ? `, then ${tv.slice(1).join(', then ')}` : ''}, with{' '}
        <Choice label="Largest episode" value={p.episodeMaxMBPerHour} options={size(p.episodeMaxMBPerHour, [2000, 4000, 8000, 15000, 0])} onChange={(v) => set('profile.episodeMaxMBPerHour', v)} />.</p>
    </>
  );
}

function ImportSummary() {
  const { s, set } = useContext(Draft);
  const strikes = s.import.strikeLimit;
  return (
    <p>Finished downloads go to {s.paths.moviesLibrary || 'no movies folder yet'} and {s.paths.tvLibrary || 'no series folder yet'}. seer replaces a stuck download after{' '}
      <Choice label="Checks before replacing" value={strikes} onChange={(v) => set('import.strikeLimit', v)}
        options={[...new Set([2, 3, 6, 12, strikes])].filter(Boolean).sort((a, b) => a - b).map((n) => [n, `${n * 5} minutes`]).concat([[0, 'no time at all: it never does']])} />.</p>
  );
}

function SubtitlesSummary() {
  const { s, set } = useContext(Draft);
  const lang = s.subtitles.languages || [];
  return (
    <p><Choice label="Subtitles" value={!!s.subtitles.enabled} options={[[true, 'seer finds subtitles'], [false, 'seer leaves subtitles alone']]} onChange={(v) => set('subtitles.enabled', v)} />
      {s.subtitles.enabled && <> in <Choice label="Subtitle languages" value={lang} onChange={(v) => set('subtitles.languages', v)}
        options={[...[['en'], ['nl'], ['en', 'nl']].filter((l) => !same(l, lang)), lang].map((l) => [l, l.length ? named(l) : 'no language yet'])} /></>}.</p>
  );
}

// trouble says in a sentence what an error of an indexer means.
export function trouble(raw = '') {
  const e = raw.toLowerCase();
  if (/timeout|timed out|deadline/.test(e)) return 'It did not answer in time.';
  if (/no such host|lookup .* on|dial tcp: lookup/.test(e)) return 'The address does not exist, or seer can\'t find it.';
  if (/connection refused|connection reset|no route|unreachable|eof\b/.test(e)) return 'seer can\'t connect to it.';
  if (/certificate|x509|tls/.test(e)) return 'Its security certificate is not in order.';
  if (/\b(401|unauthori[sz]ed)\b|api ?key/.test(e)) return 'It does not accept the API key.';
  if (/\b(403|forbidden)\b|cloudflare|captcha/.test(e)) return 'It blocks seer.';
  if (/\b429\b|too many requests/.test(e)) return 'It got too many searches. It usually works again later.';
  if (/\b404\b/.test(e)) return 'There is nothing at this address.';
  if (/\b5\d\d\b/.test(e)) return 'It has a problem of its own. It usually works again later.';
  if (/invalid character|unmarshal|xml|parse|syntax/.test(e)) return 'It gave an answer that seer does not understand.';
  return 'Its last search failed.';
}

const failingOf = (system) => (system?.indexers || []).filter((x) => x.status === 'failing');

function IndexersSummary({ system }) {
  const failing = failingOf(system);
  const n = system?.indexers?.length;
  return (
    <>
      <p>{system ? `seer searches ${count(n, 'site')}${failing.length ? `. ${failing.length === n ? 'None of them work' : `${failing.length} of them ${failing.length === 1 ? 'does' : 'do'} not work`} now` : n && system.indexers.every((x) => x.status === 'ok') ? ', and all of them work' : ''}.` : 'Checking the sites seer searches…'}</p>
      {failing.map((x) => (
        <div class="trouble" key={x.name}>
          <Icon name="warn" /><div class="grow"><strong>{x.name}</strong> {trouble(x.lastError)}
            <details class="small"><summary>Details</summary><code>{x.lastError}</code></details></div>
        </div>
      ))}
    </>
  );
}

// The others only tell; what they tell is set right below them.
const summaries = {
  quality: QualitySummary, import: ImportSummary, subtitles: SubtitlesSummary, indexers: IndexersSummary,
  general: () => { const { s } = useContext(Draft); return <p>{s.notify?.seerUrl ? `Links in emails and webhooks go to ${s.notify.seerUrl}.` : 'Emails and webhooks have no links, because seer does not know its own address.'}</p>; },
  qbittorrent: () => { const { s } = useContext(Draft); return <p>{s.qbittorrent.url ? `seer sends its downloads to qBittorrent at ${s.qbittorrent.url}, as ${s.qbittorrent.movieCategory} and ${s.qbittorrent.tvCategory}.` : 'seer can\'t download anything until it knows where qBittorrent is.'}</p>; },
  jellyfin: () => { const { s } = useContext(Draft); return <p>{s.jellyfin.url ? `People sign in and watch with Jellyfin at ${s.jellyfin.publicUrl || s.jellyfin.url}. seer looks there every six hours for what you already have.` : 'Without Jellyfin only the fallback admin can sign in.'}</p>; },
  tmdb: () => { const { s } = useContext(Draft); return <p>{s.tmdb.apiKey ? `Titles, posters and dates come from TMDB${s.tmdb.region ? `, with the dates of ${s.tmdb.region}` : ''}.` : 'seer can\'t find any title without an API key of TMDB.'}</p>; },
  users: () => { const { s } = useContext(Draft); const u = s.users || {}; return <p>{u.allowed?.length ? `Only ${listed.format(u.allowed)} and Jellyfin admins can sign in` : 'Everyone with a Jellyfin account can sign in'}, and ask for {u.weeklyLimit ? `${count(u.weeklyLimit, 'title')} a week` : 'as much as they like'}.</p>; },
  email: () => { const { s } = useContext(Draft); const e = s.notify?.email; return <p>{e?.enabled ? (e.host ? `seer sends emails through ${e.host}.` : 'Emails are on, but seer has no mail server yet.') : 'seer sends no emails.'}</p>; },
  webhooks: () => { const { s } = useContext(Draft); const l = s.notify?.webhooks || []; return <p>{l.length ? `seer sends messages to ${listed.format(l.map((h) => h.name || 'a new webhook'))}.` : 'seer sends no messages to other apps.'}</p>; },
  arr: () => <p>Copy your titles, quality and blocked releases from Sonarr and Radarr. Nothing changes there.</p>,
};

// ---------------------------------------------------------------- overview

// stateOf says how a section is doing: [state, text]. Only what seer tested is
// ok or bad; what is on but untested is 'on', the rest 'off'.
function stateOf(key, s, system) {
  const c = system?.checks?.find((x) => x.name === { qbittorrent: 'qBittorrent', jellyfin: 'Jellyfin', tmdb: 'TMDB', subtitles: 'Subtitles' }[key]);
  const checked = c ? [c.ok ? 'ok' : 'bad', c.problem || c.detail] : ['off', 'Checking…'];
  const failing = failingOf(system);
  const disk = system?.disks?.find((d) => d.error);
  const full = system?.disks?.find((d) => d.low);
  const hooks = (s.notify?.webhooks || []).length;
  switch (key) {
    case 'general': return s.notify?.seerUrl ? ['on', s.notify.seerUrl] : ['off', 'Not set, so emails have no links'];
    case 'quality': return ['on', `Movies in ${s.profile.resolutions?.[0] || 'nothing'}, series in ${s.profile.tvResolutions?.[0] || 'the same'}`];
    case 'indexers': return !system ? ['off', 'Checking…'] : failing.length ? ['bad', failing.map((x) => `${x.name}: ${trouble(x.lastError)}`).join(' ')]
      : system.indexers.length ? [system.indexers.every((x) => x.status === 'ok') ? 'ok' : 'on', `${system.indexers.length} in use`] : ['bad', 'None, so seer finds nothing'];
    case 'import': return !system ? ['off', 'Checking…'] : disk ? ['bad', `${disk.path}: ${disk.error}`] : full ? ['bad', `${full.path} is nearly full, so downloads wait`]
      : system.disks?.length ? ['ok', `${s.paths.moviesLibrary || 'No movies folder'}, ${s.paths.tvLibrary || 'no series folder'}`] : ['bad', 'No folders yet'];
    case 'subtitles': return s.subtitles.enabled ? checked : ['off', 'Off'];
    case 'users': return ['on', s.users?.weeklyLimit ? `${count(s.users.weeklyLimit, 'request')} a week` : 'No weekly limit'];
    case 'email': return s.notify?.email?.enabled ? ['on', `On, through ${s.notify.email.host || 'no server yet'}`] : ['off', 'Off'];
    case 'webhooks': return hooks ? ['on', `${hooks} set up`] : ['off', 'None'];
    case 'arr': return ['off', 'Move your library over'];
    default: return checked;
  }
}

const stateNames = { ok: 'Works', bad: 'Problem', on: 'Set up, not tested', off: 'Off' };

function Overview({ system }) {
  const { s } = useContext(Draft);
  return (
    <div class="connections">
      {SECTIONS.map(({ key, label }) => {
        const [state, text] = stateOf(key, s, system);
        return (
          <a key={key} class={`connection ${state === 'bad' ? 'bad' : ''}`} href={`#/settings/${key}`}>
            {state === 'ok' || state === 'bad' ? <Icon name={state === 'ok' ? 'check' : 'warn'} size={22} /> : <i class={`light ${state}`} />}
            <span class="grow"><strong>{label}<span class="sr">, {stateNames[state]}</span></strong><span class="small wrap">{text}</span></span><Icon name="right" />
          </a>
        );
      })}
    </div>
  );
}

// ---------------------------------------------------------------- page

function Sections({ section, system }) {
  const [find, setFind] = useState('');
  const { s } = useContext(Draft);
  const q = find.trim().toLowerCase();
  const cur = section && (SECTIONS.find((x) => x.key === section) || SECTIONS[0]);
  const Body = cur && bodies[cur.key];
  const Summary = cur && summaries[cur.key];
  const hits = SECTIONS.map((x) => ({ ...x, found: q ? x.terms.filter((t) => t.toLowerCase().includes(q)) : [], named: x.label.toLowerCase().includes(q) }))
    .filter((x) => !q || x.named || x.found.length);
  const link = (key, label, about, problem) => (
    <a key={key} href={`#/settings${key && `/${key}`}`} class={key === (cur?.key || '') ? 'on' : ''} aria-current={key === (cur?.key || '') ? 'true' : undefined}>
      <span class="grow"><strong>{label}</strong><span class="small">{about}</span></span>
      {problem && <Icon name="warn" />}
    </a>
  );
  return (
    <>
      <div class="page-head"><h1>Settings</h1></div>
      <div class="every">
        <div class="every-nav">
          <input class="search" type="search" aria-label="Find a setting" placeholder="Find a setting" value={find} onInput={(e) => setFind(e.currentTarget.value)}
            onKeyDown={(e) => { if (e.key === 'Enter' && hits.length) { setFind(''); location.hash = `#/settings/${hits[0].key}`; } }} />
          <select class="every-select" aria-label="Section" value={cur?.key || ''} onChange={(e) => { location.hash = `#/settings${e.currentTarget.value && `/${e.currentTarget.value}`}`; }}>
            <option value="">Overview</option>
            {SECTIONS.map((x) => <option key={x.key} value={x.key}>{x.label}</option>)}
          </select>
          <nav aria-label="Sections" class={q ? 'finding' : ''}>
            {!q && link('', 'Overview', 'How everything is doing')}
            {hits.map((x) => link(x.key, x.label, x.found.length ? x.found.slice(0, 3).join(', ') : x.about, stateOf(x.key, s, system)[0] === 'bad'))}
            {!hits.length && <p class="muted">No setting is called that.</p>}
          </nav>
        </div>
        <div class="every-body" key={cur?.key || ''}>
          <h2>{cur ? cur.label : 'Overview'}</h2>
          {cur ? <>{Summary && <div class="sentences"><Summary system={system} /></div>}<Body /></> : <Overview system={system} />}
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
        <Sections section={section} system={system} />
        <Error error={err} />
        {dirty && <SaveBar busy={busy} onUndo={() => { setS(saved); setErr(null); }} onSave={submit} />}
      </section>
    </Draft.Provider>
  );
}
