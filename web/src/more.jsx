// Requests, calendar, history, system and sign-in pages.
import { useState } from 'preact/hooks';
import { api, img, bytes, can, session } from './api.js';
import { useFetch } from './hooks.js';
import { Badge, Error, Spinner } from './components.jsx';

const ago = (t) => {
  const s = (Date.now() - new Date(t)) / 1000;
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  if (s < 86400 * 7) return `${Math.floor(s / 86400)} d ago`;
  return new Date(t).toLocaleDateString();
};

// ---------------------------------------------------------------- sign in

export function Login({ onDone, jellyfin }) {
  const [user, setUser] = useState('');
  const [pass, setPass] = useState('');
  const [err, setErr] = useState(null);
  const [busy, setBusy] = useState(false);
  const submit = async (e) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try { onDone((await api.post('/auth/login', { username: user, password: pass })).user); } catch (e2) { setErr(e2); }
    setBusy(false);
  };
  return (
    <form class="login" onSubmit={submit}>
      <h1 class="logo">seer</h1>
      <p class="muted">{jellyfin ? 'Sign in with your Jellyfin account' : 'Sign in'}</p>
      <label class="field"><span>User name</span><input value={user} autocomplete="username" autofocus onInput={(e) => setUser(e.currentTarget.value)} /></label>
      <label class="field"><span>Password</span><input type="password" value={pass} autocomplete="current-password" onInput={(e) => setPass(e.currentTarget.value)} /></label>
      <Error error={err} />
      <button class="primary" disabled={busy || !user}>{busy ? 'Signing in…' : 'Sign in'}</button>
    </form>
  );
}

// ---------------------------------------------------------------- requests

const reqLabels = { pending: 'Waiting for approval', approved: 'Approved', declined: 'Declined' };

export function Requests() {
  const approver = can('manage_requests');
  const [filter, setFilter] = useState(approver ? 'pending' : '');
  const { data, error, reload } = useFetch(`/requests${filter ? `?status=${filter}` : ''}`, 15000);
  const decide = async (r, d) => { await api.post(`/requests/${r.id}/${d}`); reload(); };
  return (
    <section>
      <div class="toolbar">
        <h2>{approver ? 'Requests' : 'My requests'}</h2>
        <div class="tabs">
          {[['pending', 'Waiting'], ['approved', 'Approved'], ['declined', 'Declined'], ['', 'All']].map(([k, l]) => (
            <button key={k} class={filter === k ? 'on' : ''} onClick={() => setFilter(k)}>{l}</button>
          ))}
        </div>
      </div>
      <Error error={error} />
      {!data && <Spinner />}
      {data && !data.length && <p class="muted">{filter === 'pending' ? 'No requests are waiting.' : 'No requests yet.'} Find something on Discover.</p>}
      <div class="requests">
        {(data || []).map((r) => {
          const m = r.media?.media || {};
          return (
            <div class="request" key={r.id}>
              {m.posterPath ? <img class="thumb" src={img(m.posterPath, 'w92')} alt="" /> : <div class="thumb" />}
              <div class="request-main">
                <a href={`#/media/${r.mediaId}`}><strong>{m.title || 'Removed item'}</strong></a> <span class="muted">{m.year || ''}</span>
                <div class="muted small">
                  {r.seasons?.length ? `Season${r.seasons.length > 1 ? 's' : ''} ${r.seasons.join(', ')} · ` : ''}
                  {r.requestedBy || 'unknown'} · {ago(r.createdAt)}
                  {r.decidedBy && r.status !== 'pending' ? ` · ${r.status} by ${r.decidedBy}` : ''}
                </div>
                <div class="pills">
                  <span class={`pill req-${r.status}`}>{reqLabels[r.status] || r.status}</span>
                  {r.status === 'approved' && r.media && <Badge status={r.media.status} />}
                </div>
              </div>
              {approver && r.status === 'pending' && (
                <div class="controls">
                  <button class="small primary" onClick={() => decide(r, 'approve')}>Approve</button>
                  <button class="small danger" onClick={() => decide(r, 'decline')}>Decline</button>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}

// ---------------------------------------------------------------- calendar

const iso = (d) => d.toISOString().slice(0, 10);
const addDays = (d, n) => { const x = new Date(d); x.setDate(x.getDate() + n); return x; };

export function Calendar() {
  const [start, setStart] = useState(() => { const d = new Date(); d.setHours(12); return addDays(d, -((d.getDay() + 6) % 7)); });
  const end = addDays(start, 27);
  const { data, error } = useFetch(`/calendar?from=${iso(start)}&to=${iso(end)}`);
  const byDay = {};
  (data?.entries || []).forEach((e) => (byDay[e.date] ||= []).push(e));
  const today = iso(new Date());
  const days = Array.from({ length: 28 }, (_, i) => addDays(start, i));
  const label = (e) => e.kind === 'episode'
    ? (e.episodes > 1 ? `S${e.season} · ${e.episodes} episodes` : `S${String(e.season).padStart(2, '0')}E${String(e.episode).padStart(2, '0')}${e.episodeTitle ? ` · ${e.episodeTitle}` : ''}`)
    : e.kind === 'digital' ? 'Digital / Blu-ray release' : 'In cinemas';
  return (
    <section>
      <div class="toolbar">
        <h2>Calendar</h2>
        <div class="tabs">
          <button onClick={() => setStart(addDays(start, -7))}>‹ Week</button>
          <button onClick={() => { const d = new Date(); d.setHours(12); setStart(addDays(d, -((d.getDay() + 6) % 7))); }}>Today</button>
          <button onClick={() => setStart(addDays(start, 7))}>Week ›</button>
        </div>
      </div>
      <p class="muted small">Episodes of series in your library and release dates of movies. <span class="dot have" /> downloaded · <span class="dot want" /> wanted · <span class="dot off" /> not monitored</p>
      <Error error={error} />
      {!data && <Spinner />}
      <div class="calendar">
        {days.map((d) => {
          const k = iso(d);
          const items = byDay[k] || [];
          return (
            <div key={k} class={`day ${k === today ? 'today' : ''} ${k < today ? 'past' : ''} ${items.length ? '' : 'empty'}`}>
              <div class="day-head">{d.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })}</div>
              {items.map((e, i) => (
                <a key={i} class={`cal-item ${e.hasFile ? 'have' : e.monitored ? 'want' : 'off'}`} href={`#/media/${e.mediaId}`}>
                  {e.posterPath && <img src={img(e.posterPath, 'w92')} alt="" />}
                  <span><strong>{e.title}</strong><br /><span class="small">{label(e)}</span></span>
                </a>
              ))}
            </div>
          );
        })}
      </div>
    </section>
  );
}

// ---------------------------------------------------------------- history

const kindLabels = {
  requested: ['Requested', '＋'], approved: ['Approved', '✓'], declined: ['Declined', '✕'], grabbed: ['Downloading', '⬇'],
  imported: ['Ready', '▶'], failed: ['Failed', '!'], removed: ['Torrent gone', '−'], subtitle: ['Subtitle', 'CC'], deleted: ['Deleted', '🗑'],
};

export function History({ mediaId }) {
  const [kind, setKind] = useState('');
  const [limit, setLimit] = useState(100);
  const q = new URLSearchParams({ limit });
  if (kind) q.set('kind', kind);
  if (mediaId) q.set('media', mediaId);
  const { data, error } = useFetch(`/history?${q}`, 15000);
  return (
    <div>
      {!mediaId && (
        <div class="tabs wrap">
          {[['', 'All'], ...Object.entries(kindLabels).map(([k, [l]]) => [k, l])].map(([k, l]) => (
            <button key={k} class={kind === k ? 'on' : ''} onClick={() => setKind(k)}>{l}</button>
          ))}
        </div>
      )}
      <Error error={error} />
      {data && !data.length && <p class="muted">Nothing yet.</p>}
      <ul class="history">
        {(data || []).map((e) => (
          <li key={e.id} class={`ev-${e.kind}`}>
            <span class="ev-icon" title={kindLabels[e.kind]?.[0]}>{kindLabels[e.kind]?.[1] || '•'}</span>
            <div>
              <div>{!mediaId && e.mediaId ? <a href={`#/media/${e.mediaId}`}>{e.title}</a> : null}{!mediaId && ' · '}<span class="muted">{kindLabels[e.kind]?.[0] || e.kind}</span></div>
              {e.detail && <div class="muted small release-title">{e.detail}</div>}
            </div>
            <span class="muted small" title={new Date(e.at).toLocaleString()}>{ago(e.at)}</span>
          </li>
        ))}
      </ul>
      {data && data.length >= limit && <button class="small" onClick={() => setLimit(limit + 100)}>Show more</button>}
    </div>
  );
}

// ---------------------------------------------------------------- system

export function System() {
  const { data, error, reload } = useFetch('/system', 30000);
  const [problems, setProblems] = useState(false);
  const { data: logs } = useFetch(`/system/logs${problems ? '?level=problems' : ''}`, 10000);
  const [testing, setTesting] = useState(false);
  const test = async () => { setTesting(true); try { await api.post('/indexers/test'); } catch (_) { /* shown below */ } setTesting(false); reload(); };
  if (error) return <Error error={error} />;
  if (!data) return <Spinner />;
  return (
    <section class="system">
      <h2>Status {data.problems ? <span class="pill req-declined">{data.problems} problem{data.problems > 1 ? 's' : ''}</span> : <span class="pill ok">all good</span>}</h2>
      <div class="checks">
        {data.checks.map((c) => (
          <div key={c.name} class={`check-card ${c.ok ? 'ok' : 'bad'}`}>
            <strong>{c.ok ? '●' : '○'} {c.name}</strong>
            <div class="muted small">{c.detail}</div>
            {c.problem && <div class="reasons small">{c.problem}</div>}
          </div>
        ))}
      </div>

      <div class="toolbar"><h3>Indexers</h3><button class="small" disabled={testing} onClick={test}>{testing ? 'Testing…' : 'Test all'}</button></div>
      <table class="users">
        <thead><tr><th>Indexer</th><th>Status</th><th>Last search</th><th>Last problem</th></tr></thead>
        <tbody>
          {data.indexers.map((ix) => (
            <tr key={ix.name}>
              <td>{ix.name}<div class="muted small">{[ix.movies && 'movies', ix.tv && 'series'].filter(Boolean).join(', ')}</div></td>
              <td><span class={`pill ${ix.status === 'ok' ? 'ok' : ix.status === 'failing' ? 'req-declined' : ''}`}>
                {ix.status === 'failing' ? `failing (${ix.failures}×)` : ix.status === 'ok' ? 'ok' : 'not used yet'}</span></td>
              <td class="small">{ix.lastOk ? <>{ago(ix.lastOk)} · {ix.lastResults} results · {ix.lastDuration}</> : <span class="muted">never</span>}</td>
              <td class="small reasons">{ix.lastError ? <>{ix.lastError}<div class="muted">{ago(ix.lastErrorAt)}</div></> : ''}</td>
            </tr>
          ))}
        </tbody>
      </table>

      <h3>Storage</h3>
      {data.disks.map((d) => (
        <div key={d.path} class="disk">
          <div class="small"><strong>{d.path}</strong> {d.error ? <span class="reasons">{d.error}</span> : <span class="muted">{bytes(d.free)} free of {bytes(d.total)}</span>}</div>
          {!d.error && d.total > 0 && <div class="progress"><div style={{ width: `${Math.round((1 - d.free / d.total) * 100)}%` }} /></div>}
        </div>
      ))}

      <h3>About</h3>
      <p class="muted small">
        seer {data.version} · {data.go} · up {data.uptime} · database {bytes(data.dbSize)} ·
        {' '}{data.counts.movie || 0} movies, {data.counts.tv || 0} series, {data.counts.wanted || 0} wanted, {data.counts.pendingRequests || 0} requests waiting
      </p>

      <div class="toolbar"><h3>Logs</h3><Toggle2 label="Only problems" checked={problems} onChange={setProblems} /></div>
      <div class="logs">
        {(logs || []).map((l, i) => (
          <div key={i} class={`log lvl-${l.level.toLowerCase()}`}>
            <span class="muted">{new Date(l.time).toLocaleTimeString()}</span> <b>{l.level}</b> {l.message} <span class="muted">{l.attrs}</span>
          </div>
        ))}
        {logs && !logs.length && <p class="muted">Nothing logged.</p>}
      </div>
    </section>
  );
}

function Toggle2({ label, checked, onChange }) {
  return <label class="check"><input type="checkbox" checked={checked} onChange={() => onChange(!checked)} /> {label}</label>;
}

// ---------------------------------------------------------------- users

const permInfo = [
  ['admin', 'Admin', 'Everything, including making others admin.'],
  ['request', 'Request', 'Ask for movies and series.'],
  ['auto_approve', 'Auto-approve', 'Their requests start downloading without review.'],
  ['manage_requests', 'Manage requests', 'See everyone\'s requests and approve or decline them. No weekly limit.'],
  ['manage_library', 'Manage library', 'Add, search, grab releases, monitor and remove items.'],
  ['manage_downloads', 'Manage downloads', 'See Activity and pause, resume or remove torrents.'],
  ['manage_settings', 'Manage settings', 'Change settings and see the System page.'],
  ['manage_users', 'Manage users', 'Give people permissions.'],
];

const notifyInfo = [
  ['requested', 'New requests', 'Someone asked for something (only if you can approve requests).'],
  ['approved', 'Approved', 'Your request was approved.'],
  ['declined', 'Declined', 'Your request was declined.'],
  ['grabbed', 'Download started', 'A release was found and is downloading.'],
  ['imported', 'Ready to watch', 'It\'s in the library.'],
  ['failed', 'Failed', 'A download failed and seer is looking for another.'],
  ['subtitle', 'Subtitle added', 'A missing subtitle was downloaded.'],
];

function Prefs({ user, save, admin }) {
  const [email, setEmail] = useState(user.email || '');
  const [events, setEvents] = useState(user.notifyEvents || []);
  const [all, setAll] = useState(!!user.notifyAll);
  const [msg, setMsg] = useState('');
  const mayAll = admin || (user.permissions || []).some((p) => ['admin', 'manage_requests', 'manage_downloads'].includes(p)) || user.admin;
  const submit = async () => {
    setMsg('');
    try { await save({ email, notifyEvents: events, notifyAll: all }); setMsg('Saved'); } catch (e) { setMsg(e.message); }
  };
  return (
    <fieldset>
      <legend>Notifications</legend>
      <label class="field"><span>Email address</span>
        <input type="email" value={email} placeholder="you@example.com" onInput={(e) => setEmail(e.currentTarget.value)} />
        <small class="muted">Leave empty for no email.</small></label>
      <div class="perm-list">
        {notifyInfo.map(([k, l, d]) => (
          <label key={k} class="perm">
            <input type="checkbox" checked={events.includes(k)} onChange={() => setEvents(events.includes(k) ? events.filter((x) => x !== k) : [...events, k])} />
            <span><strong>{l}</strong><br /><span class="muted small">{d}</span></span>
          </label>
        ))}
      </div>
      {mayAll && (
        <label class="check"><input type="checkbox" checked={all} onChange={() => setAll(!all)} /> About everything, not only {user.id === session.user?.id ? 'my' : 'their'} own requests</label>
      )}
      <div class="savebar inline"><button class="primary small" onClick={submit}>Save</button> <span class="muted small">{msg}</span></div>
    </fieldset>
  );
}

function UserHead({ u }) {
  return (
    <div class="user-head">
      <div class="avatar">{(u.name || '?').slice(0, 1).toUpperCase()}</div>
      <div>
        <h2>{u.name}</h2>
        <div class="muted small">
          {u.id === 'local' ? 'Fallback login (not a Jellyfin account)' : 'Jellyfin account'}
          {u.jellyfinAdmin && u.id !== 'local' ? ' · Jellyfin administrator' : ''}
          {u.gone ? ' · removed from Jellyfin' : u.disabled ? ' · disabled in Jellyfin' : ''}
          {u.lastSeen ? ` · last signed in ${ago(u.lastSeen)}` : ' · never signed in'}
        </div>
      </div>
    </div>
  );
}

export function Profile({ me, onMe }) {
  const { data: u, error, reload } = useFetch('/auth/me');
  if (error) return <Error error={error} />;
  if (!u) return <Spinner />;
  const user = u.user;
  return (
    <section class="settings">
      <UserHead u={user} />
      <Prefs user={user} save={async (p) => { const nu = await api.patch('/me', p); onMe(nu); reload(); }} />
      <fieldset>
        <legend>What you can do</legend>
        <ul class="perm-summary">
          {permInfo.filter(([k]) => user.admin || user.permissions.includes(k)).map(([k, l, d]) => <li key={k}><strong>{l}</strong> <span class="muted small">{d}</span></li>)}
        </ul>
      </fieldset>
    </section>
  );
}

export function Users() {
  const { data, error, reload } = useFetch('/users');
  const [msg, setMsg] = useState('');
  const [busy, setBusy] = useState(false);
  const importAll = async () => {
    setBusy(true); setMsg('');
    try { const r = await api.post('/users/import'); setMsg(`${r.users} users`); reload(); } catch (e) { setMsg(e.message); }
    setBusy(false);
  };
  const label = (u) => u.admin ? 'Admin' : permInfo.filter(([k]) => u.permissions.includes(k)).map(([, l]) => l).join(', ') || 'No access';
  return (
    <section>
      <div class="toolbar">
        <h2>Users</h2>
        <div><span class="muted small">{msg}</span> <button class="small" disabled={busy} onClick={importAll}>{busy ? 'Importing…' : 'Import from Jellyfin'}</button></div>
      </div>
      <p class="muted small">Everyone signs in with their Jellyfin account. Import them to set permissions before they first sign in.</p>
      <Error error={error} />
      {!data && <Spinner />}
      <div class="requests">
        {(data || []).map((u) => (
          <a key={u.id} class="request user-row" href={`#/users/${u.id}`}>
            <div class="avatar small">{u.name.slice(0, 1).toUpperCase()}</div>
            <div class="request-main">
              <strong>{u.name}</strong> {u.gone ? <span class="pill req-declined">removed from Jellyfin</span> : u.disabled && <span class="pill req-declined">disabled</span>}
              <div class="muted small">{label(u)}{u.email ? ` · ${u.email}` : ''}</div>
            </div>
            <span class="muted small">{u.lastSeen ? ago(u.lastSeen) : 'never signed in'}</span>
          </a>
        ))}
      </div>
    </section>
  );
}

export function UserEdit({ id }) {
  const { data: u, error, reload } = useFetch(`/users/${encodeURIComponent(id)}`);
  const [perms, setPerms] = useState(null);
  const [msg, setMsg] = useState('');
  if (error) return <Error error={error} />;
  if (!u) return <Spinner />;
  const cur = perms || u.permissions;
  const forced = u.jellyfinAdmin;
  const toggle = (k) => setPerms(cur.includes(k) ? cur.filter((x) => x !== k) : [...cur, k]);
  const savePerms = async () => {
    setMsg('');
    try { await api.patch(`/users/${encodeURIComponent(id)}`, { permissions: cur }); setMsg('Saved'); setPerms(null); reload(); } catch (e) { setMsg(e.message); }
  };
  const adminOn = forced || cur.includes('admin');
  return (
    <section class="settings">
      <p><a href="#/users">← Users</a></p>
      <UserHead u={u} />
      <fieldset>
        <legend>Permissions</legend>
        {forced && <p class="muted small">Administrators in Jellyfin are always admins in seer.</p>}
        <div class="perm-list">
          {permInfo.map(([k, l, d]) => (
            <label key={k} class={`perm ${k !== 'admin' && adminOn ? 'dim' : ''}`}>
              <input type="checkbox" disabled={(forced && k === 'admin') || (k !== 'admin' && adminOn) || (k === 'admin' && !session.user?.admin)}
                checked={k === 'admin' ? adminOn : adminOn || cur.includes(k)} onChange={() => toggle(k)} />
              <span><strong>{l}</strong><br /><span class="muted small">{d}</span></span>
            </label>
          ))}
        </div>
        <div class="savebar inline"><button class="primary small" disabled={!perms} onClick={savePerms}>Save permissions</button> <span class="muted small">{msg}</span></div>
      </fieldset>
      <Prefs user={u} admin save={async (p) => { await api.patch(`/users/${encodeURIComponent(id)}`, { ...p, hasPrefs: true }); reload(); }} />
      {u.id !== session.user?.id && (
        <fieldset>
          <legend>Remove</legend>
          <p class="muted small">{u.gone ? 'This account no longer exists in Jellyfin.' : 'They can still sign in again with Jellyfin and will get the default permissions.'} Their requests stay.</p>
          <button class="small danger" onClick={async () => { if (confirm(`Remove ${u.name} from seer?`)) { await api.del(`/users/${encodeURIComponent(id)}`); location.hash = '#/users'; } }}>Remove from seer</button>
        </fieldset>
      )}
    </section>
  );
}
