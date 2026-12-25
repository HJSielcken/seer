// Casting with Chrome's own button, to a TV near this browser that seer itself
// may not reach. seer still decides what plays: this page passes its orders on
// to the TV and tells what the TV does (internal/play/relay.go).
import { api } from './api.js';
import { fill, strings } from './strings.js';

const googlePlayer = 'CC1AD845'; // for videos, on every TV
const space = 'urn:x-cast:nl.sielcken.seer'; // where seer's own player on the TV listens (web/tv)
const kept = 'seer.casting'; // the key of what this browser casts

const get = () => { try { return localStorage.getItem(kept); } catch { return null; } };
const keep = (key) => { try { if (key) localStorage.setItem(kept, key); else localStorage.removeItem(kept); } catch { /* private window */ } };

// Only Chrome and its relatives can, and only from a safe address.
export const chrome = () => !!window.chrome && 'PresentationRequest' in window;
export const needsHTTPS = () => !!window.chrome && !window.isSecureContext;

let loading;
// load gets Google's script, only once somebody wants a TV.
export function load() {
  loading ||= new Promise((resolve, reject) => {
    const failed = () => { loading = null; reject(new Error('Chrome can\'t cast from here.')); };
    window.__onGCastApiAvailable = async (ok) => {
      if (!ok) { failed(); return; }
      const playerApp = (await api.get('/cast').catch(() => null))?.app || googlePlayer;
      const context = window.cast.framework.CastContext.getInstance();
      context.setOptions({ receiverApplicationId: playerApp, autoJoinPolicy: window.chrome.cast.AutoJoinPolicy.ORIGIN_SCOPED });
      resolve(context);
    };
    const script = document.createElement('script');
    script.src = 'https://www.gstatic.com/cv/js/sender/v1/cast_sender.js?loadCastFramework=1';
    script.onerror = failed;
    document.head.append(script);
  });
  return loading;
}

// connectHere has Chrome ask for a TV and connects with it. It gives the name of
// the TV, or nothing when somebody changes their mind.
export async function connectHere() {
  const context = await load();
  // What this browser has on a TV already is in seer's list, so this is for
  // another one.
  context.getCurrentSession()?.endSession(true);
  try {
    await context.requestSession();
  } catch (e) {
    if (e === 'cancel' || e?.code === 'cancel') return '';
    throw new Error('Chrome could not reach the TV.');
  }
  const session = context.getCurrentSession();
  const { friendlyName: name, capabilities } = session.getCastDevice();
  // Chrome's own list has speakers too, such as a Chromecast Audio.
  if (capabilities?.length && !capabilities.includes('video_out')) {
    session.endSession(true);
    throw new Error(fill(strings.play.noScreen, { tv: name }));
  }
  return name;
}

// letGo disconnects from the TV: always, or only from one with nothing to do.
export async function letGo(always) {
  if (always || !get()) (await load()).getCurrentSession()?.endSession(true);
}

// castHere plays something on the TV this browser is connected with, and asks for
// one when it isn't: a TV that has nothing to do lets go after a while. It gives
// the name of the TV, or nothing when somebody changes their mind.
export async function castHere(request) {
  const context = await load();
  if (!context.getCurrentSession() && !await connectHere()) return '';
  const session = context.getCurrentSession();
  const name = session.getCastDevice().friendlyName;
  const { key } = await api.post('/cast/links', { ...request, name, address: location.origin, app: session.getSessionObj().appId });
  keep(key);
  serve();
  return name;
}

const wait = (ms) => new Promise((r) => { setTimeout(r, ms); });

async function call(key, query, body) {
  const res = await fetch(`/api/cast/links/${key}${query}`, body && { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  if (res.status === 404) throw Object.assign(new Error('over'), { over: true });
  if (!res.ok) throw new Error(res.statusText);
  return res.status === 204 ? null : res.json();
}

let serving = false;
// serve goes on with what this browser casts, also after a reload. With more
// pages open one of them does it, and another when that one is closed.
export async function serve() {
  if (serving || !get() || !chrome()) return;
  serving = true;
  try {
    await navigator.locks.request(kept, async () => {
      const context = await load();
      for (let i = 0; i < 20 && !context.getCurrentSession(); i++) await wait(500);
      while (get()) await follow(context, get());
    });
  } catch { /* Chrome can't cast now: the next page tries again */ } finally {
    serving = false;
  }
}

// follow does what seer says, until the TV or another title takes over.
async function follow(context, key) {
  const session = context.getCurrentSession();
  const { CastContextEventType, SessionState } = window.cast.framework;
  let over = false;
  let media = session?.getMediaSession();
  let telling = Promise.resolve();
  // One after the other, or an old state could come last.
  const tell = (body) => {
    telling = telling.then(async () => {
      for (let i = 0; i < 5 && !over; i++) {
        try { return await call(key, '', body()); } catch (e) { if (e.over) over = true; else await wait(1000 * (i + 1)); }
      }
      return null;
    });
    return telling;
  };
  const end = () => { over = true; if (get() === key) keep(null); };
  const status = () => ({
    player: media?.playerState || 'IDLE', ended: media?.idleReason || '', position: media?.getEstimatedTime() || 0,
    content: media?.media?.contentId || '', volume: session.getVolume() ?? 0, muted: !!session.isMute(),
  });
  const changed = () => { tell(() => ({ status: status() })); };
  if (!session) {
    await tell(() => ({ gone: true }));
    end();
    return;
  }
  const watch = () => { media?.removeUpdateListener(changed); media = session.getMediaSession(); media?.addUpdateListener(changed); };
  const left = (e) => {
    if (e.sessionState === SessionState.SESSION_ENDED) tell(() => ({ gone: true })).then(end);
  };
  const { VOLUME_CHANGED } = window.cast.framework.SessionEventType;
  const { SESSION_STATE_CHANGED } = CastContextEventType;
  context.addEventListener(SESSION_STATE_CHANGED, left);
  session.addEventListener(VOLUME_CHANGED, changed);
  const said = (_, text) => { try { const m = JSON.parse(text); tell(() => ({ said: m })); } catch { /* not for seer */ } };
  session.addMessageListener(space, said);
  watch();
  if (media) changed();
  const beat = setInterval(changed, 10000);

  const run = async ({ id, message }) => {
    let error = '';
    try {
      await order(session, media, message);
      if (message.type === 'LOAD') watch();
    } catch (e) { error = String(e?.code || e?.message || e || 'failed'); }
    await tell(() => ({ done: id, error, status: status() }));
  };
  for (let after = 0; !over && get() === key;) {
    try {
      const { orders } = await call(key, `?after=${after}`);
      orders.forEach((o) => { after = o.id; run(o); });
    } catch (e) {
      if (e.over) end(); else await wait(3000);
    }
  }
  clearInterval(beat);
  over = true;
  context.removeEventListener(SESSION_STATE_CHANGED, left);
  session.removeEventListener(VOLUME_CHANGED, changed);
  session.removeMessageListener(space, said);
  media?.removeUpdateListener(changed);
}

// order hands a message to the TV by way of Chrome.
function order(session, media, m) {
  const { media: types } = window.chrome.cast;
  const press = (name, request) => new Promise((resolve, reject) => { if (media) media[name](request, resolve, reject); else reject(new Error('nothing plays')); });
  switch (m.type) {
    case 'LOAD': {
      const info = Object.assign(new types.MediaInfo(m.media.contentId, m.media.contentType), m.media);
      return session.loadMedia(Object.assign(new types.LoadRequest(info), { autoplay: m.autoplay, currentTime: m.currentTime, activeTrackIds: m.activeTrackIds }));
    }
    case 'PLAY': return press('play', null);
    case 'PAUSE': return press('pause', null);
    case 'SEEK': return press('seek', Object.assign(new types.SeekRequest(), { currentTime: m.currentTime }));
    case 'EDIT_TRACKS_INFO': return press('editTracksInfo', new types.EditTracksInfoRequest(m.activeTrackIds, m.textTrackStyle));
    case 'SET_VOLUME': return m.volume.level === undefined ? session.setMute(m.volume.muted) : session.setVolume(m.volume.level);
    case 'SEER': return session.sendMessage(space, m.message);
    case 'STOP': session.endSession(true); return null;
    default: throw new Error('this page is too old for that');
  }
}
