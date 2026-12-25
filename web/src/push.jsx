// seer as an installed app: the service worker, picking up a new version, and
// push messages on this device.
import { useEffect, useState } from 'preact/hooks';
import { api } from './api.js';
import { useFetch } from './hooks.js';
import { Error } from './components.jsx';
import { ask, toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { day } from './format.js';
import { deviceName, ios } from './device.js';
import { strings } from './strings.js';

// ---------------------------------------------------------------- the app

// startApp registers the service worker. An installed app can stay open for
// days, so coming back to it after a while also looks for a new version. An LG
// TV asks before it loads one.
export function startApp() {
  if ('serviceWorker' in navigator && import.meta.env.PROD) {
    // Never from the browser's cache, or a fix in the worker itself could wait a day.
    navigator.serviceWorker.register('/sw.js', { updateViaCache: 'none' }).catch(() => {});
  }
  if (/Web0S|webOS/i.test(navigator.userAgent)) { askForUpdates(); return; }
  let left = 0;
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) left = Date.now();
    else if (left && Date.now() - left > 15 * 60000) newVersion().then((is) => is && idle() && location.reload(), () => {});
  });
}

// askForUpdates looks for a new version while seer is open, and asks once to load
// it. It waits for a moment that nothing plays and no dialog is open.
function askForUpdates() {
  let looking = false, found = false, asked = false;
  const look = async () => {
    if (looking || asked || document.hidden) return;
    looking = true;
    try {
      found ||= await newVersion();
      if (found && idle() && document.querySelector('.shell')) { // not in the player, or while signing in
        asked = true;
        const w = strings.update;
        if (await ask({ title: w.web, text: w.webText, options: [{ label: w.webNow, value: true, kind: 'primary' }] })) location.reload();
      }
    } catch { /* the server is away: later again */ } finally { looking = false; }
  };
  setInterval(() => found && look(), 15000);
  setInterval(look, 10 * 60000);
  document.addEventListener('visibilitychange', look);
}

const script = (doc) => doc.querySelector('script[type=module][src]')?.getAttribute('src');

async function newVersion() {
  const res = await fetch('/', { cache: 'no-store' });
  if (!res.ok || res.redirected) return false;
  const theirs = script(new DOMParser().parseFromString(await res.text(), 'text/html'));
  return !!theirs && theirs !== script(document);
}

// idle: a reload loses nothing. Dialogs and forms may hold something typed.
const idle = () => !document.querySelector('dialog[open]') && !document.activeElement?.matches('input, textarea, select') && !/^#\/(settings|profile|users\/)/.test(location.hash);

// Offline is what the app shows when the server can't be reached.
export function Offline({ onRetry }) {
  useEffect(() => { addEventListener('online', onRetry); return () => removeEventListener('online', onRetry); }, []);
  return (
    <div class="login">
      <form onSubmit={(e) => { e.preventDefault(); onRetry(); }}>
        <h1 class="logo">seer</h1>
        <p>seer can't be reached. Check your connection, or try again in a minute.</p>
        <button class="primary">Try again</button>
      </form>
    </div>
  );
}

// ---------------------------------------------------------------- push

const installed = () => matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;

// why this browser can't get messages, or ''.
function obstacle() {
  if (!isSecureContext) return 'Notifications only work when you open seer over https.';
  if ('PushManager' in window && 'Notification' in window && 'serviceWorker' in navigator) return '';
  return ios && !installed() ? 'First add seer to your Home Screen: tap Share, then Add to Home Screen. Open it from there.'
    : 'This browser can\'t get notifications.';
}

// The registration, or null when there is none: .ready would wait for ever.
const worker = async () => (await navigator.serviceWorker?.getRegistration()) ? navigator.serviceWorker.ready : null;
const subscription = async () => (await worker())?.pushManager?.getSubscription() ?? null;

const keyBytes = (key) => Uint8Array.from(atob(key.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0));
const sameKey = (sub, key) => {
  const have = new Uint8Array(sub.options?.applicationServerKey || []);
  const want = keyBytes(key);
  return have.length === want.length && have.every((b, i) => b === want[i]);
};

async function turnOn(key) {
  if (await Notification.requestPermission() !== 'granted') throw new window.Error('Your browser blocks notifications from seer. Allow them in its settings for this site.');
  const reg = await worker();
  if (!reg) throw new window.Error('Reload the page and try again.');
  let sub = await reg.pushManager.getSubscription();
  if (sub && !sameKey(sub, key)) { await sub.unsubscribe(); sub = null; }
  sub ||= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(key) });
  await api.post('/push', { ...sub.toJSON(), device: deviceName() });
}

// turnOff is also for signing out: the next person here should not get your messages.
export async function turnOff() {
  const sub = await subscription().catch(() => null);
  if (!sub) return;
  await api.post('/push/remove', { endpoint: sub.endpoint }).catch(() => {});
  await sub.unsubscribe().catch(() => {});
}

// PushPanel switches messages on for this device. What they are about is
// chosen with the rest of the notifications.
export function PushPanel() {
  const { data, error, reload } = useFetch('/push', 0, { fresh: true });
  const [here, setHere] = useState(undefined); // the endpoint of this device, or null
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState(null);
  const why = obstacle();
  const look = () => subscription().then((s) => setHere(s?.endpoint || null), () => setHere(null));
  useEffect(() => { look(); }, []);
  if (!data) return error ? <Error error={error} /> : null;
  const on = !!here && data.devices.some((d) => d.endpoint === here);
  const run = async (fn) => {
    setBusy(true); setErr(null);
    try { await fn(); } catch (e) { setErr(e); }
    await Promise.all([look(), reload()]);
    setBusy(false);
  };
  const others = data.devices.filter((d) => d.endpoint !== here);
  return (
    <div class="panel">
      <h2>On this device</h2>
      {why ? <p class="muted">{why}</p> : !data.key ? <p class="muted">Push notifications are off on this server. Its log says why.</p> : (
        <>
          <label class="switch">
            <span class="field-label">Send notifications here</span>
            <input type="checkbox" role="switch" checked={on} disabled={busy || here === undefined} onChange={() => run(on ? turnOff : () => turnOn(data.key))} />
          </label>
          {on && <div class="actions"><button disabled={busy} onClick={() => run(async () => { await api.post('/push/test', { endpoint: here }); toast('Test sent. It should show up in a moment.'); })}>Send a test</button></div>}
        </>
      )}
      <Error error={err} />
      {others.length > 0 && (
        <>
          <h3>Your other devices</h3>
          <ul class="devices">
            {others.map((d) => (
              <li key={d.endpoint}><span class="grow"><strong>{d.device || 'Unknown device'}</strong><span class="muted small block">On since {day(d.createdAt)}</span></span>
                <button class="icon plain" disabled={busy} aria-label={`Switch off for ${d.device}`} title="Switch off" onClick={() => run(() => api.post('/push/remove', { endpoint: d.endpoint }))}><Icon name="x" /></button></li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
