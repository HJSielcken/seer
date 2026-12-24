// Settings: an overview of how everything is doing, and a page per section
// (#/settings/{section}). They edit one draft, saved from one bar.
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
import { Address, Connections } from './claude.jsx';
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
        <Label changed={changed}>How big a download should be</Label>
        <input type="range" min={0} max={Math.max(10000, mb)} step={500} value={mb} aria-valuetext={text} onInput={(e) => onChange(Number(e.currentTarget.value))} />
        <span class="ends muted small" aria-hidden="true"><span>Off</span><span>Bigger files</span></span>
      </label>
      {mb > 0 ? (
        <dl class="info-list">
          {RESOLUTIONS.filter((r) => used.includes(r)).map((r) => (
            <div key={r}><dt>{r}</dt><dd>{gb2(mb * goodRatio[r])} per hour<span class="muted small block">{gb(mb * goodRatio[r] * 2)} for a movie of 2 hours</span></dd></div>
          ))}
        </dl>
      ) : null}
      {mb > 0 && <p class="muted small">Smaller downloads rank lower.</p>}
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
            <b class="grow">{r}</b>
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
      <small class="muted">Tick none to get all.</small>
    </div>
  );
}

const eventKinds = [
  ['requested', 'New requests'], ['approved', 'Request approved'], ['declined', 'Request declined'], ['withdrawn', 'Request withdrawn'], ['grabbed', 'Download started'],
  ['imported', 'Ready to watch'], ['failed', 'Download failed'], ['removed', 'Download removed'], ['subtitle', 'Subtitle added'], ['deleted', 'Removed from library'],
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
        <Languages path="profile.languages" label="Accepted languages" special={{ original: 'Original language', multi: 'Several audio tracks' }} hint="Empty accepts all." />
      </Group>
      <Group title="Better versions">
        <Toggle path="profile.upgrades" label="Replace files with better versions"
          hint={`For titles with auto-download on${s.profile?.upgrades ? ', until they reach this quality:' : ''}`} />
        {s.profile?.upgrades && <Select path="profile.upgradeUntil" label="Quality" options={[['webdl', 'Your first resolution, from WEB-DL or better'], ['any', 'Your first resolution, from any source'], ['bluray', 'Your first resolution, from Blu-ray'], ['remux', 'Your first resolution, as a remux']]} />}
      </Group>
      <Group title="Taste">
        <Field path="profile.minSeeders" label="Minimum seeders" type="number" />
        <Toggle path="profile.preferX265" label="Prefer x265/HEVC" />
        <Tags path="profile.preferredWords" label="Preferred words" />
        <Tags path="profile.blockedWords" label="Blocked words" />
      </Group>
      <Group title="Timing">
        <Toggle path="profile.waitForDigital" label="Search movies only after their digital release" />
        <Field path="profile.digitalFallbackDays" label="If that date is unknown, search" type="number" unit="days after cinemas" />
        <Field path="searchIntervalMinutes" label="Search for missing titles every" type="number" unit="minutes" />
        <Field path="feedIntervalMinutes" label="Check for new downloads every" type="number" unit="minutes" hint="0 = off, otherwise at least 10." />
      </Group>
    </>
  );
}

function Indexers() {
  const { s, set } = useContext(Draft);
  const torznab = s.indexers.torznab || [];
  return (
    <>
      {[['yts', 'YTS', 'Movies'], ['eztv', 'EZTV', 'Series'], ['tpb', 'The Pirate Bay', ''], ['limetorrents', 'LimeTorrents', ''], ['1337x', '1337x', 'Needs FlareSolverr']].map(([k, l, h]) => (
        <Group key={k}>
          <Toggle path={`indexers.${k}.enabled`} label={l} hint={h} />
          <Field path={`indexers.${k}.baseUrl`} label="Base URL" />
        </Group>
      ))}
      <Group>
        <Toggle path="indexers.rutracker.enabled" label="RuTracker" hint="Needs FlareSolverr and a free account there" />
        <Field path="indexers.rutracker.baseUrl" label="Base URL" />
        <Field path="indexers.rutracker.username" label="Username" />
        <Field path="indexers.rutracker.password" label="Password" type="password" />
      </Group>
      <h3>FlareSolverr</h3>
      <Group>
        <Field path="indexers.flareSolverrUrl" label="URL" placeholder="http://flaresolverr:8191" hint="Gets past Cloudflare for LimeTorrents, 1337x and RuTracker. Byparr works too." />
      </Group>
      <h3>Torznab (Jackett / Prowlarr)</h3>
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

function QBittorrent() {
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
        <Field path="paths.moviesSavePath" label="Movies download folder" placeholder={folders?.movies || ''} />
        <Field path="paths.tvSavePath" label="Series download folder" placeholder={folders?.tv || ''} />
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
        <Field path="paths.downloadMap.from" label="Downloads folder in qBittorrent" />
        <Field path="paths.downloadMap.to" label="Same folder in seer" />
        <Field path="paths.jellyfinMap.from" label="Library folder in seer" placeholder="/data" />
        <Field path="paths.jellyfinMap.to" label="Same folder in Jellyfin" placeholder="/media" />
        <small class="muted wide">Only if the paths differ.</small>
      </Group>
      <Group title="After a download">
        <Toggle path="import.renameFiles" label="Rename files" />
        <Toggle path="import.removeAfterImport" label="Delete the download from qBittorrent after import" />
        <Field path="import.strikeLimit" label="Replace a stuck download after" type="number" unit="checks" hint="One check every 5 minutes, 0 = never." />
        <Field path="import.minFreeGB" label="Keep free on the disk" type="number" unit="GB" hint="0 = off." />
        <Tags path="import.blockedExtensions" label="Blocked file extensions" placeholder=".exe" />
      </Group>
      <Test service="library" label="Test folders" />
    </>
  );
}

function General() {
  return (
    <>
      <Group title="Address">
        <Field path="notify.seerUrl" label="Public URL" placeholder="https://seer.example.com" hint="For the links in emails and webhooks." />
      </Group>
      <Group title="Experiments">
        <Toggle path="streamInBrowser" label="Stream in the browser" hint="Pick download gets a Stream button, which plays a torrent while it comes in. Your server passes the data on and does not keep it." />
      </Group>
      {can('admin') && <Group title="Backup"><Backup /></Group>}
    </>
  );
}

function Jellyfin() {
  const { s } = useContext(Draft);
  const sync = () => api.post('/jellyfin/sync').then(() => toast('Jellyfin import started.'), (e) => toast(e.message, true));
  return (
    <Group title="Connection">
      <Field path="jellyfin.url" label="URL" placeholder="http://jellyfin:8096" />
      <Field path="jellyfin.apiKey" label="API key" type="password" hint="Dashboard → API Keys" />
      <Field path="jellyfin.publicUrl" label="Public URL for links" placeholder={s.jellyfin.url || 'https://jellyfin.example.com'} />
      <Test service="jellyfin" />
      <div class="wide"><button type="button" onClick={sync}><Icon name="refresh" size={16} />Import library now</button></div>
    </Group>
  );
}

function Playing() {
  const { s, dirty } = useContext(Draft);
  const { data } = useFetch(can('cast') ? '/cast' : null, 5000);
  return (
    <>
      <Group>
        <Toggle path="play.enabled" label="Play in seer" hint="Movies and series in the browser, for everyone with the permission Watch. Jellyfin converts what a browser can't play." />
      </Group>
      <Group title="TVs">
        <Toggle path="play.cast" label="Play on a TV" hint="On a Chromecast or a TV with Google Cast, from the app and every browser. The app and Chrome also find TVs that seer can't reach. For everyone with the permission Cast." />
        <Tags path="play.chromecasts" label="Addresses of TVs" placeholder="192.168.1.20" hint="Only for TVs that seer doesn't find by itself. In a container it finds none, unless it has network_mode: host." />
        <Field path="play.castUrl" label="Address of seer for TVs" placeholder="http://192.168.1.10:8484" hint="Where the TVs listed above get the video. Every other TV uses the public URL, or seer itself when both are in the same network." />
        {s.play.enabled && s.play.cast && data && (
          <div class="wide">
            <strong>{data.devices.length ? 'Found' : 'No TV found'}</strong>
            {data.devices.map((d) => <p key={d.id} class="inline found-tv"><Icon name="cast" />{d.name}{d.model && d.model !== d.name && <span class="muted small">{d.model}</span>}</p>)}
            <p class="muted small">{dirty ? 'Save to look again.' : 'seer looks every half a minute.'}</p>
          </div>
        )}
      </Group>
    </>
  );
}

function Subtitles() {
  return (
    <>
      <Group title="What you want">
        <Toggle path="subtitles.enabled" label="Find subtitles after import" />
        <Toggle path="subtitles.preferNonHI" label="No hearing-impaired (HI) tags" />
        <Toggle path="subtitles.upgrade" label="Replace subtitles when a better match appears" />
        <Languages path="subtitles.languages" label="Languages" />
      </Group>
      <Group title="Sites without an account">
        <Toggle path="subtitles.subVault" label="SubVault" hint="Series" />
        <Toggle path="subtitles.yify" label="YIFY Subtitles" hint="Movies" />
      </Group>
      <Group title="OpenSubtitles.com">
        <Field path="subtitles.openSubtitlesApiKey" label="API key" type="password" hint="Movies and series. Create one at opensubtitles.com → Profile → API consumers." />
        <Field path="subtitles.openSubtitlesUsername" label="Username (optional)" hint="Without an account you get about 5 a day." />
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
      <Group title="New users">
        <div class="field wide">
          <Label changed={changed}>New users can</Label>
          <div class="checks-inline">
            {[['watch', 'Watch'], ['cast', 'Cast'], ['request', 'Request'], ['auto_approve', 'Auto-approve'], ['manage_requests', 'Manage requests'], ['manage_library', 'Manage library'], ['manage_downloads', 'Manage downloads'], ['manage_settings', 'Manage settings'], ['manage_users', 'Manage users']].map(([k, l]) => (
              <Check key={k} label={l} checked={v.includes(k)} onChange={(on) => onChange(on ? [...v, k] : v.filter((x) => x !== k))} />
            ))}
          </div>
          {v.some((x) => ['manage_settings', 'manage_users'].includes(x)) && <small class="warn"><Icon name="warn" size={16} />Every new user can then change {v.includes('manage_users') ? 'permissions' : 'these settings'}.</small>}
        </div>
        <Tags path="users.allowed" label="Only these Jellyfin users may sign in" placeholder="User name" hint="Empty lets every Jellyfin user in. Jellyfin admins can always sign in." />
      </Group>
      <Group title="Limits">
        <Field path="users.weeklyLimit" label="Requests per user per week" type="number" hint="0 = no limit" />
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
        <Toggle path="notify.email.smtps" label="SMTPS" hint="On for port 465, off for 587" />
        <Toggle path="notify.email.insecureSkipVerify" label="Ignore certificate errors" hint="Not recommended" />
        <Field path="notify.email.from" label="From address" placeholder="seer <noreply@example.com>" />
      </Group>
      {can('manage_users') && <p>Choose who gets which emails under <a href="#/users">Users</a>.</p>}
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

function Claude() {
  const { s, saved } = useContext(Draft);
  return (
    <>
      <Group>
        <div class="wide"><Toggle path="mcp.enabled" label="Let Claude use seer" hint="Claude can look at your library, history and logs, search, add titles and start downloads. Only administrators can connect it, and it never sees passwords or API keys." /></div>
        {saved.mcp?.enabled && <Address url={`${(s.notify?.seerUrl || location.origin).replace(/\/+$/, '')}/mcp`} />}
      </Group>
      {can('admin') && <Group title="Connected apps"><Connections /></Group>}
    </>
  );
}

const bodies = { general: General, quality: Quality, indexers: Indexers, qbittorrent: QBittorrent, import: Import, jellyfin: Jellyfin, play: Playing, arr: Arr, subtitles: Subtitles, tmdb: TMDB, users: UsersSection, email: Email, webhooks: Webhooks, claude: Claude };

// ---------------------------------------------------------------- what needs a look

const listed = new Intl.ListFormat('en-GB');
const count = (n, one) => `${n || 'no'} ${one}${n === 1 ? '' : 's'}`;

const failingOf = (system) => (system?.indexers || []).filter((x) => x.status === 'failing');

// missing says what a section can't do without, or nothing.
const missing = {
  indexers: (s, system) => system && !system.indexers.length && 'No indexer is on, so seer finds nothing.',
  qbittorrent: (s) => !s.qbittorrent.url && 'seer can\'t download anything until it knows where qBittorrent is.',
  import: (s) => {
    const none = [!s.paths.moviesLibrary && 'movies', !s.paths.tvLibrary && 'series'].filter(Boolean);
    return none.length > 0 && `There is no folder for ${listed.format(none)} yet.`;
  },
  jellyfin: (s) => !s.jellyfin.url && 'Without Jellyfin only the fallback admin can sign in.',
  tmdb: (s) => !s.tmdb.apiKey && 'seer can\'t find any title without an API key of TMDB.',
  email: (s) => s.notify?.email?.enabled && !s.notify.email.host && 'Emails are on, but there is no mail server yet.',
};

// Warnings stands above a section while something in it needs a look.
function Warnings({ section, system }) {
  const { s } = useContext(Draft);
  const text = missing[section]?.(s, system);
  const failing = section === 'indexers' ? failingOf(system) : [];
  if (!text && !failing.length) return null;
  return (
    <div class="warnings">
      {text && <div class="trouble"><Icon name="warn" /><div class="grow">{text}</div></div>}
      {failing.map((x) => (
        <div class="trouble" key={x.name}>
          <Icon name="warn" /><div class="grow"><strong>{x.name}</strong> {x.trouble}
            <details class="small"><summary>Details</summary><code>{x.lastError}</code></details></div>
        </div>
      ))}
    </div>
  );
}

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
    case 'indexers': return !system ? ['off', 'Checking…'] : failing.length ? ['bad', failing.map((x) => `${x.name}: ${x.trouble}`).join(' ')]
      : system.indexers.length ? [system.indexers.every((x) => x.status === 'ok') ? 'ok' : 'on', `${system.indexers.length} in use`] : ['bad', 'None, so seer finds nothing'];
    case 'import': return !system ? ['off', 'Checking…'] : disk ? ['bad', `${disk.path}: ${disk.error}`] : full ? ['bad', `${full.path} is nearly full, so downloads wait`]
      : system.disks?.length ? ['ok', `${s.paths.moviesLibrary || 'No movies folder'}, ${s.paths.tvLibrary || 'no series folder'}`] : ['bad', 'No folders yet'];
    case 'subtitles': return s.subtitles.enabled ? checked : ['off', 'Off'];
    case 'play': return s.play?.enabled ? ['on', s.play.cast ? 'In the browser and on TVs' : 'In the browser'] : ['off', 'Off'];
    case 'users': return ['on', s.users?.weeklyLimit ? `${count(s.users.weeklyLimit, 'request')} a week` : 'No weekly limit'];
    case 'email': return s.notify?.email?.enabled ? ['on', `On, through ${s.notify.email.host || 'no server yet'}`] : ['off', 'Off'];
    case 'webhooks': return hooks ? ['on', `${hooks} set up`] : ['off', 'None'];
    case 'claude': return s.mcp?.enabled ? ['on', 'On'] : ['off', 'Off'];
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
  const hits = SECTIONS.map((x) => ({ ...x, found: q ? x.terms.filter((t) => t.toLowerCase().includes(q)) : [], named: x.label.toLowerCase().includes(q) }))
    .filter((x) => !q || x.named || x.found.length);
  const link = (key, label, found, problem) => (
    <a key={key} href={`#/settings${key && `/${key}`}`} class={key === (cur?.key || '') ? 'on' : ''} aria-current={key === (cur?.key || '') ? 'true' : undefined}>
      <span class="grow"><strong>{label}</strong>{found && <span class="small">{found}</span>}</span>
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
            {!q && link('', 'Overview')}
            {hits.map((x) => link(x.key, x.label, x.found.slice(0, 3).join(', '), stateOf(x.key, s, system)[0] === 'bad'))}
            {!hits.length && <p class="muted">No setting is called that.</p>}
          </nav>
        </div>
        <div class="every-body" key={cur?.key || ''}>
          <h2>{cur ? cur.label : 'Overview'}</h2>
          {cur ? <><Warnings section={cur.key} system={system} /><Body /></> : <Overview system={system} />}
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
