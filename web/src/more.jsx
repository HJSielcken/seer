// Requests, calendar, history, system and sign-in pages.
import { useEffect, useState } from 'preact/hooks';
import { api, bytes, can } from './api.js';
import { useFetch, useList, useParam, usePhone } from './hooks.js';
import { Badge, Check, Error, Filters, Progress, Seg, Skeleton, Thumb } from './components.jsx';
import { useCommands } from './commands.js';
import { ask, toast } from './dialog.jsx';
import { entryLabel } from './home.jsx';
import { canWithdraw, requestPart, withdraw } from './withdraw.jsx';
import { Icon } from './icons.jsx';
import { askReason } from './note.jsx';
import { Menu } from './menu.jsx';
import { addDays, ago, iso, plural } from './format.js';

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
    <div class="login">
      <form onSubmit={submit}>
        <h1 class="logo">seer</h1>
        <p>{jellyfin ? 'Sign in with your Jellyfin account' : 'Sign in'}</p>
        <label class="field"><span class="field-label">User name</span><input value={user} autocomplete="username" autofocus onInput={(e) => setUser(e.currentTarget.value)} /></label>
        <label class="field"><span class="field-label">Password</span><input type="password" value={pass} autocomplete="current-password" onInput={(e) => setPass(e.currentTarget.value)} /></label>
        <Error error={err} />
        <button class="primary" disabled={busy || !user}>{busy ? 'Signing in…' : 'Sign in'}</button>
      </form>
    </div>
  );
}

// ---------------------------------------------------------------- requests

const reqLabels = { pending: 'Waiting for approval', approved: 'Approved', declined: 'Declined', withdrawn: 'Withdrawn' };
const reqFilters = [['all', 'All'], ['pending', 'Waiting'], ['approved', 'Approved'], ['declined', 'Declined'], ['withdrawn', 'Withdrawn']];

// useDecision opens the question of an email's Approve or Decline button,
// #/requests?approve=12. The link itself decides nothing: mail programs and
// scanners follow links too.
function useDecision(approver, decide) {
  const params = new URLSearchParams(location.hash.split('?')[1]);
  const id = Number(params.get('approve') || params.get('decline'));
  const [, clearApprove] = useParam('approve', '', { replace: true });
  const [, clearDecline] = useParam('decline', '', { replace: true });
  useEffect(() => {
    if (!id) return;
    const declining = !params.get('approve');
    clearApprove('');
    clearDecline('');
    if (!approver) { toast('Your account can\'t approve requests.', true); return; }
    api.get('/requests').then(async (list) => {
      const r = list.find((x) => x.id === id);
      if (!r || r.status !== 'pending') {
        toast(r?.decidedBy ? `This request is already ${r.status} by ${r.decidedBy}.` : 'This request is no longer waiting for approval.', true);
        return;
      }
      if (declining) { if (await decide(r, 'decline')) toast('The request is declined.'); return; }
      const title = `${r.media?.title || 'this item'}${r.media?.year ? ` (${r.media.year})` : ''}`;
      const v = await ask({
        title: `Approve the request for ${title}?`,
        text: `Requested by ${r.requestedBy || 'someone unknown'}${requestPart(r) ? ` · ${requestPart(r)}` : ''} · ${ago(r.createdAt)}`,
        options: [{ label: 'Approve', value: 'approve', kind: 'primary' }],
      });
      if (v && await decide(r, v)) toast(`The request for ${title} is approved.`);
    }).catch((e) => toast(e.message, true));
  }, [id]);
}

export function Requests() {
  const approver = can('manage_requests');
  const [show, setFilter] = useParam('show', 'all');
  const filter = reqFilters.some(([k]) => k === show) ? show : 'all';
  const { data: found, error, reload } = useFetch(`/requests${filter !== 'all' ? `?status=${filter}` : ''}`, 15000, { keep: true });
  // The totals and the list appear together.
  const { data: all, error: allError } = useFetch('/requests', 15000);
  const data = all || allError ? found : null;
  const [who, setWho] = useParam('by');
  const [q, setQ] = useParam('q', '', { replace: true });
  const words = q.trim().toLowerCase();
  const by = (r) => r.requestedBy || 'someone unknown';
  const n = (k) => all?.filter((r) => k === 'all' || r.status === k).length;
  const people = [...new Set((all || []).map(by))].sort((a, b) => a.localeCompare(b));
  const shown = (data || []).filter((r) => (!who || by(r) === who)
    && (!words || `${r.media?.title || ''}\n${by(r)}`.toLowerCase().includes(words)));
  const decide = async (r, d) => {
    const body = d === 'decline' ? await askReason(r) : {};
    if (!body) return false;
    let ok = true;
    try { await api.post(`/requests/${r.id}/${d}`, body); } catch (e) { ok = false; toast(e.message, true); }
    reload();
    return ok;
  };
  useDecision(approver, decide);
  const phone = usePhone();
  const shows = reqFilters.map(([k, l]) => [k, l, n(k)]);
  const askers = approver && (people.length > 1 || who) ? [['', 'Everyone', n(filter)],
    ...people.map((p) => [p, p, all.filter((r) => by(r) === p && (filter === 'all' || r.status === filter)).length])] : null;
  // What waits for you comes first, apart from the rest.
  const mine = approver && filter !== 'pending' ? shown.filter((r) => r.status === 'pending') : [];
  const rest = mine.length ? shown.filter((r) => r.status !== 'pending') : shown;

  const row = (r) => {
    const m = r.media || {};
    return (
      <article class="row-item request" key={r.id}>
        <Thumb path={m.posterPath} />
        <div class="grow">
          <div><a href={r.mediaId ? `#/media/${r.mediaId}` : `#/tmdb/${m.type}/${m.tmdbId}`}><strong>{m.title || 'Removed item'}</strong></a> <span class="muted">{m.year || ''}</span></div>
          <div class="muted small">
            Requested by <strong class="who">{by(r)}</strong>
            {requestPart(r) && ` · ${requestPart(r)}`} · {ago(r.createdAt)}
            {r.decidedBy && r.status !== 'pending' ? ` · ${r.status} by ${r.decidedBy}` : ''}
          </div>
          {r.reason && <p class="note">{r.reason}</p>}
          <div class="inline">
            {r.status === 'approved' && r.media ? <Badge status={r.media.status} /> : <span class={`tag req-${r.status}`}>{reqLabels[r.status] || r.status}</span>}
            {!r.mediaId && <span class="muted small">No longer in the library</span>}
          </div>
        </div>
        {approver && r.status === 'pending' ? (
          <div class="actions">
            <button class="primary" onClick={() => decide(r, 'approve')}><Icon name="check" size={16} />Approve</button>
            <button class="danger" onClick={() => decide(r, 'decline')}>Decline</button>
          </div>
        ) : canWithdraw(r) && (
          <Menu small label={`More for the request for ${m.title}`} items={[{ label: 'Withdraw request', icon: 'x', danger: true, run: async () => { await withdraw(r); reload(); } }]} />
        )}
      </article>
    );
  };
  const choice = (label, value, onChange, options) => (
    <select aria-label={label} value={value} onChange={(e) => onChange(e.currentTarget.value)}>
      {options.map(([v, l, c]) => <option key={v} value={v}>{l}{c != null ? ` (${c})` : ''}</option>)}
    </select>
  );
  return (
    <section class="with-side">
      <div class="page-head"><h1>{approver ? 'Requests' : 'My requests'}</h1></div>
      <aside class="side-col" aria-label="Summary and filters">
        {phone
          ? <div class="request-filters">{choice('Show', filter, setFilter, shows)}{askers && choice('Requested by', who, setWho, askers)}</div>
          : <>
            <Filters label="Show" value={filter} onChange={setFilter} options={shows} />
            {askers && <Filters label="Requested by" value={who} onChange={setWho} options={askers} />}
          </>}
      </aside>
      <div class="main-col" key={data ? 'list' : 'wait'}>
      <input class="search" type="search" aria-label="Search requests" placeholder={approver ? 'Search by title or person' : 'Search by title'} value={q} onInput={(e) => setQ(e.currentTarget.value)} />
      <Error error={error} />
      {!data && !error && <Skeleton kind="rows" />}
      {data && !shown.length && <p class="muted">{words ? `Nothing here matches “${q.trim()}”.` : who ? `Nothing here from ${who}.` : filter === 'pending' ? 'No requests are waiting.' : filter === 'all' ? 'No requests yet.' : `No ${filter} requests.`} <a href="#/search">Find something to request.</a></p>}
      {mine.length > 0 && <><h2 class="group-head">Waiting for you</h2><div class="rows">{mine.map(row)}</div></>}
      {rest.length > 0 && <>{mine.length > 0 && <h2 class="group-head">Earlier requests</h2>}<div class="rows">{rest.map(row)}</div></>}
      </div>
    </section>
  );
}

// ---------------------------------------------------------------- calendar

const monday = () => { const d = new Date(); d.setHours(12); return addDays(d, -((d.getDay() + 6) % 7)); };

export function Calendar() {
  const [from, setFrom] = useParam('from', iso(monday()));
  const start = /^\d{4}-\d\d-\d\d$/.test(from) ? new Date(`${from}T12:00`) : monday();
  const setStart = (d) => setFrom(iso(d));
  const end = addDays(start, 27);
  // The grid moves by all four weeks it shows, so no day is skipped. The list
  // on a phone moves by one.
  const [step, stepName] = useList() ? [7, 'Week'] : [28, 'Month'];
  const { data, error } = useFetch(`/calendar?from=${iso(start)}&to=${iso(end)}`, 60000, { keep: true });
  const byDay = {};
  (data?.entries || []).forEach((e) => (byDay[e.date] ||= []).push(e));
  const now = iso(new Date());
  const days = Array.from({ length: 28 }, (_, i) => addDays(start, i));
  const label = (d) => d.toLocaleDateString('en-GB', { day: 'numeric', month: 'long' });
  return (
    <section class="full">
      <div class="page-head">
        <h1>Calendar</h1>
        <p class="lead">{label(start)} to {label(end)}</p>
        <div class="actions">
          <button onClick={() => setStart(addDays(start, -step))} aria-label={`Previous ${stepName.toLowerCase()}`}><Icon name="left" size={16} />{stepName}</button>
          <button onClick={() => setStart(monday())}>Today</button>
          <button onClick={() => setStart(addDays(start, step))} aria-label={`Next ${stepName.toLowerCase()}`}>{stepName}<Icon name="right" size={16} /></button>
        </div>
      </div>
      <p class="legend small">Episodes of series in your library and release dates of movies.
        <span><i class="cell have" />Ready</span><span><i class="cell want" />Wanted</span><span><i class="cell skipped" />Not monitored</span></p>
      <Error error={error} />
      <div class="calendar" aria-busy={!data && !error}>
        {days.map((d) => {
          const k = iso(d);
          const items = byDay[k] || [];
          return (
            <div key={k} class={`day ${k === now ? 'today' : ''} ${k < now ? 'past' : ''} ${items.length ? '' : 'empty'}`}>
              <div class="day-head"><b>{d.toLocaleDateString('en-GB', { weekday: 'short' })} {d.getDate()}</b> <span>{d.toLocaleDateString('en-GB', { month: 'short' })}</span></div>
              {items.map((e, i) => (
                <a key={i} class={`cal-item ${e.hasFile ? 'have' : e.monitored ? 'want' : 'off'}`} href={`#/media/${e.mediaId}`}>
                  <Thumb path={e.posterPath} />
                  <span><strong>{e.title}</strong><span class="small">{entryLabel(e)}</span></span>
                </a>
              ))}
              {k === now && !items.length && <span class="muted small">Nothing today</span>}
            </div>
          );
        })}
      </div>
    </section>
  );
}

// ---------------------------------------------------------------- history

export const kindLabels = {
  requested: ['Requested', 'plus'], approved: ['Approved', 'check'], declined: ['Declined', 'x'], withdrawn: ['Withdrawn', 'x'], grabbed: ['Download started', 'activity'],
  imported: ['Ready', 'play'], failed: ['Failed', 'warn'], removed: ['Torrent gone', 'trash'], subtitle: ['Subtitle', 'subtitle'], deleted: ['Deleted', 'trash'],
  upgraded: ['Better version', 'up'], waiting: ['Waiting for disk space', 'warn'], broken: ['Something broke', 'warn'], solved: ['Works again', 'check'],
  problem: ['Problem reported', 'warn'], answered: ['Problem answered', 'check'],
};

// History lists what happened, everywhere or to one title. onKind shows the
// choice of kinds above the list.
export function History({ mediaId, kind = '', onKind }) {
  const [limit, setLimit] = useState(100);
  const q = new URLSearchParams({ limit });
  if (kind) q.set('kind', kind);
  if (mediaId) q.set('media', mediaId);
  const { data, error } = useFetch(`/history?${q}`, 15000, { keep: true });
  return (
    <div>
      {onKind && (
        <Seg label="Kind" value={kind} onChange={onKind} options={[['', 'All'], ...Object.entries(kindLabels).map(([k, [l]]) => [k, l])]} />
      )}
      <Error error={error} />
      {data && !data.length && <p class="muted">Nothing yet.</p>}
      <ul class="history">
        {(data || []).map((e) => (
          <li key={e.id} class={`ev-${e.kind}`}>
            <Icon name={kindLabels[e.kind]?.[1] || 'info'} size={20} />
            <div class="grow">
              {!mediaId && e.title && (e.mediaId ? <a href={`#/media/${e.mediaId}`}><strong>{e.title}</strong></a> : <strong>{e.title}</strong>)}{' '}
              <span class={mediaId ? '' : 'muted'}>{kindLabels[e.kind]?.[0] || e.kind}</span>
              {e.detail && <div class="muted small wrap">{e.detail}</div>}
            </div>
            <time class="muted small" title={new Date(e.at).toLocaleString('en-GB')}>{ago(e.at)}</time>
          </li>
        ))}
      </ul>
      {data && data.length >= limit && <button onClick={() => setLimit(limit + 100)}>Show more</button>}
    </div>
  );
}

// ---------------------------------------------------------------- system

export function System() {
  const { data, error, reload } = useFetch('/system', 30000);
  const [level, setLevel] = useParam('logs');
  const problems = level === 'problems';
  const setProblems = (on) => setLevel(on ? 'problems' : '');
  const { data: logs } = useFetch(`/system/logs${problems ? '?level=problems' : ''}`, 10000, { keep: true });
  const [testing, setTesting] = useState(false);
  const test = async () => { setTesting(true); try { await api.post('/indexers/test'); } catch (_) { /* shown below */ } setTesting(false); reload(); };
  useCommands([{ label: problems ? 'Show all log lines' : 'Show only problems in the logs', icon: 'list', run: () => setProblems(!problems) }]);
  if (error && !data) return <Error error={error} />;
  if (!data) return <Skeleton kind="rows" />;
  const c = data.counts;
  return (
    <section>
      <div class="page-head">
        <h1>{data.problems ? <>{plural(data.problems, 'problem')}<br />to look at</> : <>Everything<br />works</>}</h1>
        <p class="lead">
          {plural(c.movie || 0, 'movie')}, {c.tv || 0} series, {c.missing || 0} missing.<br />
          {plural(c.pendingRequests || 0, 'request')} waiting.
        </p>
      </div>
      <div class="checks">
        {data.checks.map((x) => (
          <div key={x.name} class={`check-card ${x.ok ? 'ok' : 'bad'}`}>
            <strong><Icon name={x.ok ? 'check' : 'warn'} />{x.name}</strong>
            {x.detail && <div class="small">{x.detail}</div>}
            {x.problem && <div class="small">{x.problem}</div>}
          </div>
        ))}
      </div>

      <div class="section-head"><h2>Indexers</h2><button disabled={testing} onClick={test}>{testing ? 'Testing…' : 'Test all'}</button></div>
      <div class="table-wrap">
        <table class="list">
          <thead><tr><th>Indexer</th><th>Status</th><th>Last search</th><th>Last problem</th></tr></thead>
          <tbody>
            {data.indexers.map((ix) => (
              <tr key={ix.name}>
                <td class="cell-title"><strong>{ix.name}</strong><div class="muted small">{[ix.movies && 'movies', ix.tv && 'series'].filter(Boolean).join(', ')}</div></td>
                <td><span class={`tag ${ix.status === 'ok' ? 'have' : ix.status === 'failing' ? 'missing' : ''}`}>
                  {ix.status === 'failing' ? `Failing (${ix.failures}×)` : ix.status === 'ok' ? 'Working' : 'Not used yet'}</span></td>
                <td data-label="Last search" class="small">{ix.lastOk ? `${ago(ix.lastOk)}, ${plural(ix.lastResults, 'result')}, ${ix.lastDuration}` : <span class="muted">never</span>}</td>
                <td data-label="Last problem" class="small">{ix.lastError ? <span class="bad wrap">{ix.lastError} <span class="muted">{ago(ix.lastErrorAt)}</span></span> : ''}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <h2>Storage</h2>
      {data.disks.map((d) => (
        <div key={d.path} class="disk">
          <div><strong>{d.path}</strong> {d.error ? <span class="bad">{d.error}</span> : <span class="muted">{bytes(d.free) || '0 B'} free of {bytes(d.total)}</span>}</div>
          {d.low && <div class="small bad">Downloads wait until there is more than {bytes(d.minFree)} free.</div>}
          {!d.error && d.total > 0 && <Progress value={1 - d.free / d.total} />}
        </div>
      ))}

      <h2>About</h2>
      <p>seer {data.version}, {data.go}, up {data.uptime}, database {bytes(data.dbSize)}</p>

      <div class="section-head"><h2>Logs</h2><Check label="Only problems" checked={problems} onChange={setProblems} /></div>
      <div class="logs" tabindex={0} role="log" aria-label="Logs">
        {(logs || []).map((l, i) => (
          <div key={i} class={`log lvl-${l.level.toLowerCase()}`}>
            <span class="muted">{new Date(l.time).toLocaleTimeString('en-GB')}</span> <b>{l.level}</b> {l.message} <span class="muted">{l.attrs}</span>
          </div>
        ))}
        {logs && !logs.length && <p class="muted">Nothing logged.</p>}
      </div>
    </section>
  );
}
