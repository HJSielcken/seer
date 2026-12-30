import { onTV } from './webos.js';

// session.user is the signed-in user ({name, admin, ...}), and streams whether the server
// streams torrents; set by main.jsx.
export const session = { user: null, streams: false, onUnauthorized: null };
export const isAdmin = () => !!session.user?.admin;
// can(p) mirrors the server's permission check.
// A TV has no bars and remotes of other TVs, so there nobody can cast. may(p) is without that.
export const may = (p) => !!session.user && (session.user.admin || (session.user.permissions || []).includes(p) || (session.user.permissions || []).includes('admin'));
export const can = (p) => !(onTV && p === 'cast') && may(p);

// ApiError is the server saying what is wrong: not a mistake in the web app.
export class ApiError extends Error {}

// changes counts what this browser changed on the server. An answer that was
// asked for before the latest change may be out of date.
export const changes = { count: 0, listeners: new Set() };

async function req(method, path, body) {
  try {
    return await send(method, path, body);
  } finally {
    if (method !== 'GET' && !path.startsWith('/auth/')) {
      changes.count++;
      changes.listeners.forEach((f) => f());
    }
  }
}

async function send(method, path, body) {
  const res = await fetch('/api' + path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 401 && path !== '/auth/me' && path !== '/auth/login' && session.onUnauthorized) session.onUnauthorized();
  if (res.status === 204 || res.status === 202) return null;
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new ApiError((data && data.error) || res.statusText);
  return data;
}

// stream hands over each line of an answer that comes in parts.
async function stream(path, on, signal) {
  const res = await fetch('/api' + path, { signal });
  if (res.status === 401 && session.onUnauthorized) session.onUnauthorized();
  if (!res.ok) throw new ApiError((await res.json().catch(() => null))?.error || res.statusText);
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
  for (let rest = '';;) {
    const { value, done } = await reader.read();
    if (done) return;
    const lines = (rest + value).split('\n');
    rest = lines.pop();
    lines.filter(Boolean).forEach((l) => on(JSON.parse(l)));
  }
}

export const api = {
  stream,
  // quiet is for what a player says all the time, which changes nothing that
  // is on another page.
  quiet: send,
  get: (p) => req('GET', p),
  post: (p, b) => req('POST', p, b || {}),
  put: (p, b) => req('PUT', p, b),
  patch: (p, b) => req('PATCH', p, b),
  del: (p) => req('DELETE', p),
};

export const img = (path, size = 'w342') => (path ? `https://image.tmdb.org/t/p/${size}${path}` : null);

export function bytes(n) {
  if (!n) return '';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return `${n.toFixed(i >= 3 ? 1 : 0)} ${u[i]}`;
}

export function eta(s) {
  if (s < 0) return '∞';
  if (!s) return '';
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60);
  return h ? `${h} h ${m} min` : `${m} min`;
}
