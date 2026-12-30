// What every component shares: talking with the chat it is in (MCP Apps, over
// postMessage), and small things to draw with. Everything a title or release
// is called goes in as text, never as HTML.
'use strict';

const h = (tag, props, ...children) => {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'width') el.style.width = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  el.append(...children.flat().filter((c) => c !== undefined && c !== null && c !== false && c !== ''));
  return el;
};

const chat = (() => {
  let last = 0;
  const waiting = new Map();
  const handlers = {};
  const post = (m) => window.parent.postMessage({ jsonrpc: '2.0', ...m }, '*');
  window.addEventListener('message', (e) => {
    const m = e.data;
    if (e.source !== window.parent || !m || m.jsonrpc !== '2.0') return;
    if (m.method) {
      handlers[m.method]?.(m.params || {});
      if (m.id !== undefined) post({ id: m.id, result: {} });
      return;
    }
    const w = waiting.get(m.id);
    waiting.delete(m.id);
    if (m.error) w?.reject(new Error(m.error.message || 'That didn’t work'));
    else w?.resolve(m.result);
  });
  return {
    on: (method, f) => { handlers[method] = f; },
    notify: (method, params) => post({ method, params }),
    ask: (method, params) => new Promise((resolve, reject) => { waiting.set(++last, { resolve, reject }); post({ id: last, method, params }); }),
  };
})();

const answerOf = (r) => {
  const text = r?.content?.find((c) => c.type === 'text')?.text;
  if (r?.isError) throw new Error(text || 'That didn’t work');
  if (r?.structuredContent) return r.structuredContent;
  try { return JSON.parse(text); } catch { return {}; }
};

// tool calls one of seer's tools.
const tool = async (name, args) => answerOf(await chat.ask('tools/call', { name, arguments: args }));

// say puts a question in the chat, as if the person asked it.
const say = (text) => chat.ask('ui/message', { role: 'user', content: [{ type: 'text', text }] });

const app = document.getElementById('app');

// start draws what the tool answered, once it is there.
async function start(show) {
  const theme = (c) => {
    if (c?.theme) document.documentElement.dataset.theme = c.theme;
    for (const [k, v] of Object.entries(c?.styles?.variables || {})) if (v && k.startsWith('--')) document.documentElement.style.setProperty(k, v);
  };
  chat.on('ui/notifications/host-context-changed', theme);
  chat.on('ui/notifications/tool-cancelled', () => app.replaceChildren(h('p', { class: 'empty' }, 'Stopped.')));
  chat.on('ui/notifications/tool-result', (r) => {
    try { show(answerOf(r)); } catch (e) { app.replaceChildren(h('p', { class: 'bad wrap', role: 'alert' }, e.message)); }
  });
  let height = 0;
  new ResizeObserver(() => {
    const now = Math.ceil(document.documentElement.getBoundingClientRect().height);
    if (now !== height) chat.notify('ui/notifications/size-changed', { width: document.documentElement.scrollWidth, height: height = now });
  }).observe(document.documentElement);
  try {
    theme((await chat.ask('ui/initialize', { protocolVersion: '2026-01-26', appInfo: { name: 'seer', version: '1' }, appCapabilities: {} }))?.hostContext);
  } catch { /* it can still send the answer */ }
  chat.notify('ui/notifications/initialized', {});
}

// button runs something. While it does nobody can press it again, and what
// went wrong is written under it.
function button(label, run, cls, name) {
  const b = h('button', { class: cls, type: 'button', 'aria-label': name }, label);
  b.addEventListener('click', async (e) => {
    e.stopPropagation();
    const at = b.closest('.acts') || b;
    at.parentElement.querySelector(':scope > .oops')?.remove();
    b.disabled = true;
    try { await run(b); } catch (err) { at.after(h('p', { class: 'oops bad small wrap', role: 'alert' }, err.message)); } finally { b.disabled = false; }
  });
  return b;
}

const said = (text) => h('p', { class: 'said', role: 'status' }, text);

const labels = {
  available: 'Ready', partial: 'Incomplete', downloading: 'Downloading', wanted: 'Searching', notfound: 'No release found', space: 'No disk space', waiting: 'Waiting for release',
  unmonitored: 'In library', pending: 'Waiting for approval', declined: 'Declined',
  queued: 'Queued', completed: 'Importing', imported: 'Ready', failed: 'Failed', removed: 'Removed',
};
const tag = (status, text) => status && h('span', { class: `tag ${status === 'imported' ? 'available' : status}` }, text || labels[status] || status);

const bytes = (n) => (n >= 1e12 ? `${(n / 1e12).toFixed(1)} TB` : n >= 1e10 ? `${Math.round(n / 1e9)} GB` : n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : n >= 1e6 ? `${Math.round(n / 1e6)} MB` : `${Math.ceil(n / 1e3)} kB`);
const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;
const lasts = (s) => (s < 60 ? 'less than a minute' : s < 3600 ? `${Math.round(s / 60)} min` : s < 86400 ? `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min` : plural(Math.round(s / 86400), 'day'));
const ago = (t) => { const s = (Date.now() - new Date(t)) / 1000; return s < 60 ? 'just now' : `${lasts(s)} ago`; };
const list = (...parts) => parts.filter(Boolean).join(' · ');
const sources = { bluray: 'Blu-ray', webdl: 'WEB-DL', webrip: 'WEBRip', remux: 'Remux', hdtv: 'HDTV', dvd: 'DVD' };
const named = (t) => (t.year ? `${t.title} (${t.year})` : t.title);
const idOf = (t) => `${t.type === 'tv' ? 'the series' : 'the movie'} ${named(t)} (tmdbId ${t.tmdbId})`;
const part = (season, episodes) => season && (episodes?.length === 1 ? `Season ${season}, episode ${episodes[0]}` : `Season ${season}`);

function poster(path, title, size = 'w342') {
  const box = h('div', { class: 'poster' }, title);
  if (path) {
    const img = h('img', { src: `https://image.tmdb.org/t/p/${size}${path}`, alt: '', loading: 'lazy' });
    img.addEventListener('error', () => img.remove());
    box.append(img);
  }
  return box;
}

const busyStates = ['queued', 'downloading', 'completed'];

// downloadCard shows one download, with a way to stop it.
function downloadCard(d, refresh) {
  const t = d.torrent;
  const busy = busyStates.includes(d.status);
  const pct = d.status === 'imported' ? 100 : Math.floor((d.progress || 0) * 100);
  const card = h('div', { class: 'card' },
    h('div', { class: 'dl-top' },
      h('div', { class: 'grow' }, h('strong', { class: 'wrap' }, d.title), d.season ? h('div', { class: 'small muted' }, part(d.season, d.episodes)) : null),
      tag(d.status)),
    h('div', { class: 'small muted wrap dl-name' }, d.release),
    busy && h('div', { class: 'bar', role: 'progressbar', 'aria-valuenow': pct, 'aria-valuemin': 0, 'aria-valuemax': 100, 'aria-label': `Download of ${d.title}` }, h('i', { width: `${pct}%` })),
    h('div', { class: 'small num dl-line' }, list(busy && `${pct}%`, bytes(d.size), t?.speed > 0 && `${(t.speed / 1e6).toFixed(1)} MB/s`, t?.eta > 0 && pct < 100 && `${lasts(t.eta)} left`,
      t && busy && pct < 100 && plural(t.seeds, 'seeder'), d.indexer, !busy && ago(d.updatedAt))),
    d.error && h('p', { class: 'small bad wrap' }, d.error));
  if (d.status === 'queued' || d.status === 'downloading') {
    const acts = h('div', { class: 'acts' });
    const ask = () => acts.replaceChildren(button('Cancel', choose));
    const stop = (another) => async () => { await tool('cancel_download', { ids: [d.id], another }); await refresh(); };
    const choose = () => acts.replaceChildren(button('Stop and look for another', stop(true), 'danger'), button('Stop', stop(false), 'danger'), button('Keep it', ask));
    ask();
    card.append(acts);
  }
  return card;
}

// follow keeps the cards of some downloads up to date in a box, while they are
// busy and someone can see them.
function follow(box, downloads, ids) {
  const until = Date.now() + 45 * 60e3;
  let timer;
  const draw = (ds) => {
    clearTimeout(timer);
    // Not while someone is choosing what to do with one.
    if (!box.querySelector('button.danger')) box.replaceChildren(...ds.map((d) => downloadCard(d, refresh)));
    if (ds.some((d) => busyStates.includes(d.status)) && Date.now() < until) timer = setTimeout(tick, 5000);
  };
  const load = async () => (await tool('downloads', { ids })).downloads || [];
  const refresh = async () => { const ds = await load(); box.replaceChildren(); draw(ds); };
  const tick = async () => {
    if (document.hidden) { timer = setTimeout(tick, 5000); return; }
    try { draw(await load()); } catch { timer = setTimeout(tick, 15000); }
  };
  draw(downloads);
}
