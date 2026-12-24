// seer's service worker: shows push messages, and lets the installed app open
// while the server can't be reached. Pages always come from the server first,
// so a new version is on screen the next time seer opens. Nothing under /api
// is ever kept.
const SHELL = 'seer-shell-1';
const ASSETS = 'seer-assets-1'; // names with a hash, so what is in here is never old
const home = new URL('./', self.location).href;

self.addEventListener('install', () => self.skipWaiting());

self.addEventListener('activate', (e) => e.waitUntil((async () => {
  for (const k of await caches.keys()) if (k !== SHELL && k !== ASSETS) await caches.delete(k);
  await self.clients.claim();
})()));

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  if (e.request.method !== 'GET' || !url.href.startsWith(home)) return;
  const path = url.href.slice(home.length);
  if (path.startsWith('api/') || path.startsWith('open.html')) return;
  if (e.request.mode === 'navigate') e.respondWith(page(e.request));
  else if (path.startsWith('assets/')) e.respondWith(asset(e.request));
});

async function page(request) {
  try {
    const res = await fetch(request);
    // A sign-in page of a proxy in front, or an error, is not seer.
    if (res.ok && !res.redirected && (res.headers.get('Content-Type') || '').startsWith('text/html')) await remember(res.clone());
    return res;
  } catch (err) {
    const old = await (await caches.open(SHELL)).match(home);
    if (old) return old;
    throw err;
  }
}

async function remember(res) {
  try {
    const shell = await caches.open(SHELL);
    const before = await shell.match(home);
    const text = await res.clone().text();
    if (!text.includes('id="app"')) return;
    if (before && (await before.text()) === text) return;
    await caches.delete(ASSETS); // of the version before
    await shell.put(home, res);
  } catch { /* a full disk must not keep the page away */ }
}

async function asset(request) {
  const cache = await caches.open(ASSETS).catch(() => null);
  const hit = await cache?.match(request);
  if (hit) return hit;
  const res = await fetch(request);
  // An asset of an older version gets the page instead, which isn't one.
  if (cache && res.ok && !(res.headers.get('Content-Type') || '').startsWith('text/html')) cache.put(request, res.clone()).catch(() => {});
  return res;
}

self.addEventListener('push', (e) => {
  let m = {};
  try { m = e.data.json(); } catch { /* shown without text: a push has to show something */ }
  e.waitUntil(self.registration.showNotification(m.title || 'seer', {
    body: m.body || '', icon: 'icon-192.png', badge: 'badge.png', data: { page: m.page || '' },
  }));
});

self.addEventListener('notificationclick', (e) => {
  e.notification.close();
  const url = `${home}#/${e.notification.data?.page || ''}`;
  e.waitUntil((async () => {
    const open = (await self.clients.matchAll({ type: 'window', includeUncontrolled: true })).find((c) => c.url.startsWith(home));
    if (!open) return self.clients.openWindow(url);
    await open.focus();
    return open.navigate(url).catch(() => self.clients.openWindow(url));
  })());
});

// The browser gave this device a new address.
self.addEventListener('pushsubscriptionchange', (e) => e.waitUntil((async () => {
  const sub = e.newSubscription || (e.oldSubscription && await self.registration.pushManager.subscribe(e.oldSubscription.options));
  if (!sub) return;
  const { devices } = await (await fetch('api/push')).json();
  const device = devices.find((d) => d.endpoint === e.oldSubscription?.endpoint)?.device || 'This device';
  const send = (path, body) => fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  await send('api/push', { ...sub.toJSON(), device });
  if (e.oldSubscription && e.oldSubscription.endpoint !== sub.endpoint) await send('api/push/remove', { endpoint: e.oldSubscription.endpoint });
})()));
