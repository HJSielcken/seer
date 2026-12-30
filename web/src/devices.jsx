// The list of devices: this one, the TVs, and the phones and browsers that have seer open. It is
// the same list in the player, the remote and behind the cast button. What plays goes on on the
// device you pick; when nothing plays, that is where Play goes. The same as ui/Devices.kt in the app.
//
// seer does the moving (internal/play/move.go). The old device pauses at once, and stops when the
// new one really plays. So with a TV that is off or a phone that went away it is still there, paused.
import { useEffect, useState } from 'preact/hooks';
import { api, changes, may } from './api.js';
import { castHere, chrome, connectHere, letGo, load, needsHTTPS } from './chromecast.js';
import { Choice } from './choice.jsx';
import { desktop } from './desktop.js';
import { deviceName, isScreen, myID, onScreen } from './device.js';
import { ask, toast } from './dialog.jsx';
import { useFetch } from './hooks.js';
import { aboutTV, choosePlayer, fromChrome } from './play-on.jsx';
import { castPath } from './playing.js';
import { fill, strings } from './strings.js';
import { onTV } from './webos.js';

const w = strings.play;
const sleep = (ms) => new Promise((r) => { setTimeout(r, ms); });

// ---------------------------------------------------------------- this device

const shown = () => (document.hidden ? new Promise((r) => { document.addEventListener('visibilitychange', r, { once: true }); }).then(shown) : null);

const watchMoved = (m) => (m.stream ? `#/watch/stream/${m.stream}?move=${m.id}` : `#/watch/${m.mediaId}/${m.season}/${m.episode}?move=${m.id}`);

// useOpenHere has other devices find this one while seer is on the screen, and plays what
// they send. A TV has a way of its own (from-phone.jsx).
export function useOpenHere(on) {
  useEffect(() => {
    if (!on) return undefined;
    let over = false, asking, got = '';
    const stop = () => asking?.abort();
    const hide = () => { if (document.hidden) stop(); };
    document.addEventListener('visibilitychange', hide);
    (async () => {
      while (!over) {
        await shown();
        if (over) return;
        asking = new AbortController();
        const late = setTimeout(stop, 40000); // a computer that slept may never hear the end of a call
        try {
          const res = await fetch('/api/screens/open', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: myID(), name: deviceName(), kind: desktop ? 'desktop' : undefined, got }), signal: asking.signal });
          if (!res.ok) throw Object.assign(new Error(res.statusText), { status: res.status });
          const { move } = await res.json();
          if (move && move.id !== got && !over) {
            got = move.id;
            // The player that is open makes room.
            if (/^#\/watch\//.test(location.hash)) location.replace(watchMoved(move)); else location.hash = watchMoved(move);
          }
        } catch (e) {
          if (!over && !document.hidden) await sleep(e.status ? 30000 : 3000);
        } finally { clearTimeout(late); }
      }
    })();
    return () => { over = true; stop(); document.removeEventListener('visibilitychange', hide); };
  }, [on]);
}

// ---------------------------------------------------------------- moving

let moving = null; // {id, from, to}: what is on its way to another device
const watchers = new Set();
const setMoving = (next) => { moving = next; watchers.forEach((fn) => fn({})); };

// useMoving gives the name of the device where what plays at a place starts now, or "".
export function useMoving(from) {
  const [, redraw] = useState();
  useEffect(() => { watchers.add(redraw); return () => watchers.delete(redraw); }, []);
  return moving?.from === from ? moving.to : '';
}

// follow waits until a move is over, and has done or failed(why) happen then. goes() is
// false once something else came in its place.
async function follow(id, name, { goes, failed, done }) {
  for (let was = 'waiting', until = Date.now() + 360000; goes() && Date.now() < until;) {
    let now;
    try { now = await api.quiet('GET', `/move/${id}?was=${was}`); } catch (e) {
      if (e instanceof TypeError) { await sleep(2000); continue; } // the network is away for a moment
      failed(e.message);
      return;
    }
    if (!goes()) return;
    if (now.state === 'tap' && was !== 'tap') toast(fill(w.pressPlay, { device: name }));
    was = now.state;
    if (was === 'failed') { failed(now.error); return; }
    if (was === 'done') { toast(fill(w.playingOn, { tv: name })); done(); return; }
  }
}

const refresh = () => { changes.count++; changes.listeners.forEach((f) => f()); }; // the bars show it at once

let sent = ''; // the last one that sendTo started
// sendTo starts a movie, an episode or a stream on a phone or browser that has seer open.
export async function sendTo(screen, name, { mediaId, season, episode, stream, position }) {
  const failed = (why) => toast(why, true);
  try {
    const { id } = await api.quiet('POST', '/move', { to: { screen }, mediaId, season, episode, stream, position });
    sent = id;
    toast(fill(w.startingOn, { device: name }));
    await follow(id, name, { goes: () => sent === id, failed, done: refresh });
  } catch (e) { failed(e.message); }
}

const placeOf = (from) => from.device || from.link || 'here';
const stays = (why) => toast(fill(w.notMoved, { why }), true);

// moveTo has what plays go on elsewhere. from is {device} for a TV, {play} for the player
// here or {link} for the app on a TV, with what is on in state; to is {here}, {device},
// {screen} or {chrome}, and a name. done comes once it plays there.
async function moveTo(from, to, state, done) {
  const { device, play, link } = from;
  let m;
  try {
    m = await api.quiet('POST', '/move', { from: { device, play, link }, to: { device: to.device, screen: to.screen }, ...state?.() });
  } catch (e) { stays(e.message); return; }
  if (to.here) { setMoving(null); location.hash = watchMoved(m); return; }
  const mine = { id: m.id, from: placeOf(from), to: to.name };
  setMoving(mine);
  if (to.chrome) {
    const { mediaId, season, episode, stream, position, audio, subtitle } = m;
    try {
      if (!await castHere({ mediaId, season, episode, stream, position, audio: audio < 0 ? undefined : audio, subtitle, move: m.id })) { setMoving(null); return; }
    } catch (e) { setMoving(null); stays(e.message); return; }
  }
  await follow(m.id, to.name, {
    goes: () => moving === mine, // or another device was chosen
    failed: stays,
    done: () => {
      if (!onTV) choosePlayer({ id: to.device || (to.screen ? onScreen + to.screen : fromChrome), name: to.name });
      done?.();
      refresh();
    },
  });
  if (moving === mine) setMoving(null);
}

// ---------------------------------------------------------------- the list

// OpenThere says how a phone or browser gets in the list.
const OpenThere = () => may('watch') && <p class="muted small devices-hint">{w.openThere}</p>;

// useScreens gives the other phones and browsers that have seer open.
const useScreens = () => useFetch(may('watch') ? `/screens?self=${myID()}` : null, 5000).data || [];
const aboutScreen = (s) => [w[s.kind], s.title && fill(s.paused ? w.pausedNow : w.playsNow, { title: s.title })].filter(Boolean).join('\n');

// Devices is that list, with a tick at where it plays now (from), or else at what Play goes to
// (chosen). from is as in moveTo, and state tells how it plays here. While something plays, onPick
// comes when somebody chose, onMove when it has to pause here and done once it plays there. When nothing does, onPick gets the
// device, or null for this one, and whether something plays there.
export function Devices({ from, state, chosen, onPick, onMove, done }) {
  const { data: tvs } = useFetch(may('cast') || may('watch') ? castPath() : null, 5000);
  const screens = useScreens();
  const casts = tvs?.casts || [];
  const playsHere = !!from && !from.device;
  // Chrome only asks for a TV right after a press, so its script comes first.
  const [ready, setReady] = useState(false);
  const canChrome = !onTV && may('cast') && !!tvs && !tvs.off && chrome();
  useEffect(() => { if (canChrome) load().then(() => setReady(true), () => {}); }, [canChrome]);
  // The app on a TV isn't in its own list.
  const devices = (tvs?.devices || []).filter((d) => !from?.link || !casts.some((c) => c.device.id === d.id && c.play && from.content?.includes(c.play.id)));
  const rows = [
    ...(playsHere || may('watch') ? [{ key: 'here', name: w.thisDevice, about: desktop ? w.desktop : onTV ? w.webos : w.browser, to: { here: true } }] : []),
    ...devices.map((d) => ({
      key: d.id, name: d.name, about: aboutTV(d, casts), to: { device: d.id },
      on: casts.find((c) => c.device.id === d.id && c.play && !c.error)?.play.title,
    })),
    ...screens.map((s) => ({ key: onScreen + s.id, name: s.name, about: aboutScreen(s), to: { screen: s.id }, on: s.title })),
  ];
  let at = from ? from.device || 'here' : 'here';
  if (!from && chosen) {
    at = (rows.find((r) => r.key === chosen.id) || (!isScreen(chosen.id) && rows.find((r) => r.to.device && r.name === chosen.name)))?.key;
    // One that isn't in the list now is still what Play goes to.
    if (!at) rows.splice(1, 0, { key: at = 'chosen', name: chosen.name });
  }
  if (ready) rows.push({ key: 'chrome', name: devices.length ? w.anotherTV : w.findTV, about: w.chromeLooks, to: { chrome: true } });
  const pick = async (key) => {
    const { name, to, on } = rows.find((r) => r.key === key);
    if (from && key === at) { onPick(); return; }
    if (!from && !to?.chrome) { onPick(key === 'here' ? null : key === 'chosen' ? chosen : { id: key, name }, !!on); return; }
    if (on && !await ask({ title: fill(w.replaceSure, { device: name }), text: fill(w.replaceText, { title: on }), options: [{ label: w.play, value: true, kind: 'primary' }] })) return;
    if (!to.chrome) { onPick(); onMove?.(); moveTo(from, { ...to, name }, state, done); return; }
    try {
      const found = await connectHere();
      if (!found) { if (from) onPick(); return; }
      // seer casts to a TV it finds itself, as that goes on without this page.
      const known = devices.find((d) => d.name === found && !d.id.startsWith('link-'));
      if (known) await letGo(true);
      if (!from) { onPick(known || { id: fromChrome, name: found }, !!known && casts.some((c) => c.device.id === known.id)); return; }
      onPick();
      onMove?.();
      moveTo(from, known ? { device: known.id, name: known.name } : { chrome: true, name: found }, state, done);
    } catch (e) { toast(e.message, true); }
  };
  return (
    <>
      {rows.length > 0 && <Choice label={w.devices} options={rows.map((r) => [r.key, r.name, r.about])} value={at} onPick={pick} />}
      {may('cast') && !!tvs && !tvs.off && !devices.length && !screens.length && <p class="muted">{w.noTV}{needsHTTPS() && ` ${w.needsHTTPS}`}</p>}
      <OpenThere />
    </>
  );
}
