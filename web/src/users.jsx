// Users, one user's permissions, and your own settings.
import { useState } from 'preact/hooks';
import { api, can, session } from './api.js';
import { clearCache, useFetch, useParam } from './hooks.js';
import { Check, Error, Filters, Skeleton } from './components.jsx';
import { ask, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { ago } from './format.js';
import { PushPanel } from './push.jsx';

const permInfo = [
  ['admin', 'Admin', 'Everything, including making others admin.'],
  ['request', 'Request', 'Ask for movies and series.'],
  ['auto_approve', 'Auto-approve', 'Their requests start downloading without review.'],
  ['manage_requests', 'Manage requests', 'See everyone\'s requests and approve, decline or withdraw them. No weekly limit.'],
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
  ['upgraded', 'Better version', 'A file was replaced by a better release.'],
  ['broken', 'Something breaks', 'An indexer, qBittorrent, Jellyfin or the disk needs a look, and when it works again (only if you can manage settings).'],
  ['problem', 'Problem reported', 'Something is wrong with a title (only if you can manage the library).'],
  ['answered', 'Problem answered', 'Someone answered or solved a problem you reported.'],
];

const flip = (list, k) => (list.includes(k) ? list.filter((x) => x !== k) : [...list, k]);

function Option({ label, about, checked, onChange, disabled }) {
  return (
    <label class={`option ${disabled ? 'dim' : ''}`}>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={onChange} />
      <span><strong>{label}</strong><span class="muted small">{about}</span></span>
    </label>
  );
}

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
    <div class="panel">
      <h2>Notifications</h2>
      <label class="field"><span class="field-label">Email address</span>
        <input type="email" value={email} placeholder="you@example.com" onInput={(e) => setEmail(e.currentTarget.value)} />
        <small class="muted">Leave empty for no email.</small></label>
      <div class="options">
        {notifyInfo.map(([k, l, d]) => <Option key={k} label={l} about={d} checked={events.includes(k)} onChange={() => setEvents(flip(events, k))} />)}
      </div>
      {mayAll && <Check label={`About everything, not only ${user.id === session.user?.id ? 'my' : 'their'} own requests`} checked={all} onChange={setAll} />}
      <div class="actions"><button class="primary" onClick={submit}>Save notifications</button><span role="status">{msg}</span></div>
    </div>
  );
}

function UserHead({ u }) {
  return (
    <div class="page-head user-head">
      <h1>{u.name}</h1>
      <p class="lead">
        {u.id === 'local' ? 'Fallback login (not a Jellyfin account)' : 'Jellyfin account'}
        {u.jellyfinAdmin && u.id !== 'local' ? ', Jellyfin administrator' : ''}
        {u.gone ? ', removed from Jellyfin' : u.disabled ? ', disabled in Jellyfin' : ''}<br />
        {u.lastSeen ? `Last signed in ${ago(u.lastSeen)}` : 'Never signed in'}
      </p>
    </div>
  );
}

export function Profile({ onMe }) {
  const { data: u, error, reload } = useFetch('/auth/me', 0, { fresh: true });
  if (error && !u) return <Error error={error} />;
  if (!u?.user) return <Skeleton kind="rows" n={5} />;
  const user = u.user;
  return (
    <section class="narrow">
      <UserHead u={user} />
      <Prefs user={user} save={async (p) => { const nu = await api.patch('/me', p); onMe(nu); reload(); }} />
      <PushPanel />
      <div class="panel">
        <h2>What you can do</h2>
        <ul class="can">
          {permInfo.filter(([k]) => user.admin || (user.permissions || []).includes(k)).map(([k, l, d]) => <li key={k}><Icon name="check" /><span><strong>{l}</strong><span class="muted small">{d}</span></span></li>)}
        </ul>
      </div>
    </section>
  );
}

export function Users() {
  const { data, error, reload } = useFetch('/users', 60000);
  const [busy, setBusy] = useState(false);
  const importAll = async () => {
    setBusy(true);
    try { const r = await api.post('/users/import'); toast(`${r.users} users imported.`); reload(); } catch (e) { toast(e.message, true); }
    setBusy(false);
  };
  const [chosen, setShow] = useParam('show');
  const kinds = {
    '': () => true, admin: (u) => u.admin, member: (u) => !u.admin && !u.gone && !u.disabled,
    never: (u) => !u.lastSeen, off: (u) => u.gone || u.disabled,
  };
  const show = kinds[chosen] ? chosen : '';
  const n = (k) => data?.filter(kinds[k]).length;
  const list = (data || []).filter(kinds[show]);
  const label = (u) => u.admin ? 'Admin' : permInfo.filter(([k]) => (u.permissions || []).includes(k)).map(([, l]) => l).join(', ') || 'No access';
  return (
    <section class="with-side">
      <div class="page-head"><h1>Users</h1></div>
      <aside class="side-col" aria-label="Summary and filters">
        <Filters label="Show" value={show} onChange={setShow} options={[
          ['', 'Everyone', n('')], ['admin', 'Admins', n('admin')], ['member', 'Members', n('member')],
          ['never', 'Never signed in', n('never')], ['off', 'Disabled or removed', n('off')]]} />
        <p class="muted">Everyone signs in with their Jellyfin account. Import them to set permissions before they first sign in.</p>
        <div class="actions">
          <button disabled={busy} onClick={importAll}><Icon name="refresh" size={16} />{busy ? 'Importing…' : 'Import from Jellyfin'}</button>
          <a class="button" href="#/settings/users">Settings for new users</a>
        </div>
      </aside>
      <div class="main-col">
      <Error error={error} />
      {!data && !error && <Skeleton kind="rows" />}
      {data && !list.length && <p class="muted">Nobody.</p>}
      <div class="rows" hidden={!list.length}>
        {list.map((u) => (
          <a key={u.id} class="row-item" href={`#/users/${encodeURIComponent(u.id)}`}>
            <b class="initial" aria-hidden="true">{(u.name || '?').slice(0, 1).toUpperCase()}</b>
            <span class="grow">
              <strong>{u.name}</strong> {u.gone ? <span class="tag missing">Removed from Jellyfin</span> : u.disabled && <span class="tag missing">Disabled</span>}
              <span class="muted small block">{label(u)}{u.email ? ` · ${u.email}` : ''}</span>
            </span>
            <span class="muted small">{u.lastSeen ? ago(u.lastSeen) : 'never signed in'}</span>
            <Icon name="right" />
          </a>
        ))}
      </div>
      </div>
    </section>
  );
}

export function UserEdit({ id }) {
  const path = `/users/${encodeURIComponent(id)}`;
  const { data: u, error, reload } = useFetch(path, 0, { fresh: true });
  const [perms, setPerms] = useState(null);
  const [msg, setMsg] = useState('');
  if (error && !u) return <Error error={error} />;
  if (!u) return <Skeleton kind="rows" n={5} />;
  const cur = perms || u.permissions || [];
  const forced = u.jellyfinAdmin;
  // Without admin you can't change admins or yourself, nor give what you don't have.
  const lockedOut = !session.user?.admin && (u.admin || u.id === session.user?.id);
  const adminOn = forced || cur.includes('admin');
  const savePerms = async () => {
    setMsg('');
    try { await api.patch(path, { permissions: cur }); setMsg('Saved'); setPerms(null); reload(); } catch (e) { setMsg(e.message); }
  };
  const remove = async () => {
    if (!await ask({ title: `Remove ${u.name} from seer?`, text: 'Their requests stay.', options: [{ label: 'Remove', value: true, kind: 'danger' }] })) return;
    try { await api.del(path); clearCache(); location.hash = '#/users'; } catch (e) { toast(e.message, true); }
  };
  return (
    <section class="narrow">
      <a class="back" href="#/users"><Icon name="left" size={16} />Users</a>
      <UserHead u={u} />
      <div class="panel">
        <h2>Permissions</h2>
        {forced && <p class="muted small">Administrators in Jellyfin are always admins in seer.</p>}
        <div class="options">
          {permInfo.map(([k, l, d]) => (
            <Option key={k} label={l} about={d} onChange={() => setPerms(flip(cur, k))}
              disabled={(forced && k === 'admin') || (k !== 'admin' && adminOn) || lockedOut || !can(k)}
              checked={k === 'admin' ? adminOn : adminOn || cur.includes(k)} />
          ))}
        </div>
        <div class="actions"><button class="primary" disabled={!perms} onClick={savePerms}>Save permissions</button><span role="status">{msg}</span></div>
      </div>
      <Prefs user={u} admin save={async (p) => { await api.patch(path, { ...p, hasPrefs: true }); reload(); }} />
      {u.id !== session.user?.id && (
        <div class="panel">
          <h2>Remove</h2>
          <p>{u.gone ? 'This account no longer exists in Jellyfin.' : 'They can still sign in again with Jellyfin and will get the default permissions.'} Their requests stay.</p>
          <button class="danger" onClick={remove}><Icon name="trash" size={16} />Remove from seer</button>
        </div>
      )}
    </section>
  );
}
