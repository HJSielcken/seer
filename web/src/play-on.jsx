// Where Play plays: on this device, or on the TV, phone or browser somebody chose with
// the button at the top right of Home. The same as ui/PlayOn.kt in the app.
import { useEffect, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { castHere, chrome, connectHere, letGo, load, needsHTTPS } from './chromecast.js';
import { Choice } from './choice.jsx';
import { tvLine } from './device.js';
import { Modal, toast } from './dialog.jsx';
import { aboutScreen, Devices, OpenThere, sendTo, useScreens } from './devices.jsx';
import { useRefresh } from './hooks.js';
import { Icon } from './icons.jsx';
import { choices, useTVs } from './playing.js';
import { fill, strings } from './strings.js';
import { onTV } from './webos.js';

const w = strings.play;
const kept = 'seer.player';
export const fromChrome = 'chrome'; // the id of a TV that only Chrome finds

// The id of a phone or browser that has seer open starts with this.
const onScreen = 'screen:';
const isScreen = (x) => !!x?.id.startsWith(onScreen);

// Somebody who comes back the next day shouldn't start something on the TV by
// accident, so a TV is forgotten this many hours after it was chosen or used.
export const playerHours = 6;

// ---------------------------------------------------------------- the TV of this browser

let tv; // {id, name, at}, or null for this device
const read = () => {
  try {
    const x = JSON.parse(localStorage.getItem(kept));
    return x?.id && Date.now() - x.at < playerHours * 3600000 ? x : null;
  } catch { return null; }
};
tv = read();
const watchers = new Set();
const tell = () => watchers.forEach((fn) => fn({}));
const again = () => { tv = read(); tell(); };
addEventListener('storage', (e) => { if (e.key === kept || e.key === null) again(); });

// player is what Play plays on. An LG TV plays by itself.
export const player = () => (tv && !onTV && can(isScreen(tv) ? 'watch' : 'cast') ? tv : null);

// choosePlayer makes Play go to a TV ({id, name}), or without one to this device.
export function choosePlayer(to) {
  tv = to ? { id: to.id, name: to.name, at: Date.now() } : null;
  try { if (tv) localStorage.setItem(kept, JSON.stringify(tv)); else localStorage.removeItem(kept); } catch { /* private window */ }
  tell();
}

// steers tells whether this browser is connected with a TV that plays something, so
// that the bar shows what somebody started on the TV itself.
export function steers(cast, devices) {
  const to = player();
  return !!to && !isScreen(to) && (devices.find((d) => d.id === to.id) || devices.find((d) => d.name === to.name))?.id === cast.device.id;
}

// aboutTV is what stands under a TV: what plays with it, and what is on it now.
export function aboutTV(tv, casts) {
  const on = casts.find((c) => c.device.id === tv.id && c.play && !c.error);
  if (!on) return tvLine(tv);
  return `${tvLine(tv)}\n${fill(on.state === 'paused' ? w.pausedNow : w.playsNow, { title: [on.play.title, on.play.line].filter(Boolean).join(' ') })}`;
}

export function usePlayer() {
  const [, redraw] = useState();
  useEffect(() => { watchers.add(redraw); return () => watchers.delete(redraw); }, []);
  useRefresh((returned) => { if (returned) again(); });
  return player();
}

// useCanCast tells whether somebody may play on a TV. It doesn't look for one:
// a button that comes and goes with the TV seems broken while the TV is off.
export function useCanCast() {
  const { off } = useTVs();
  return can('cast') && !onTV && !off;
}

// useCanChoose tells whether there is something to choose: also phones and browsers.
function useCanChoose() {
  const castable = useCanCast();
  return castable || (can('watch') && !onTV);
}

// ---------------------------------------------------------------- playing

export const watchHref = (id, e, at) => `#/watch/${id}/${e.season}/${e.episode}${at === undefined ? '' : `?at=${at}`}`;

// play starts a movie or an episode on the chosen player: where you left off, or
// at a number of seconds. Who may only play on a TV chooses one first.
export function play(mediaId, e, at) {
  const to = player();
  if (isScreen(to)) { choosePlayer(to); sendTo(to.id.slice(onScreen.length), to.name, { mediaId, season: e.season, episode: e.episode, position: at }); }
  else if (to) castTo(to, { mediaId, season: e.season, episode: e.episode, position: at, ...choices() });
  else if (can('watch')) location.hash = watchHref(mediaId, e, at);
  else openPlayers(() => play(mediaId, e, at));
}

// castTo plays something on a TV and tells whether that worked. A TV can have
// another id than when it was chosen: one that only Chrome finds is in seer's
// list for as long as it plays.
export async function castTo(to, request) {
  try {
    const { devices } = await api.get('/cast');
    const there = devices.find((d) => d.id === to.id) || devices.find((d) => d.name === to.name);
    let { name } = to;
    if (there || !chrome()) await api.post('/cast', { device: (there || to).id, ...request });
    else name = await castHere(request);
    if (!name) return false;
    choosePlayer({ id: to.id, name });
    toast(fill(w.playingOn, { tv: name }));
    return true;
  } catch (e) { toast(e.message, true); return false; }
}

// ---------------------------------------------------------------- choosing

// Players lists this device (unless only the TVs are asked for), the TVs of seer, the
// other phones and browsers that have it open and, in Chrome, a way to look for another one. onPick gets one of them, or null for
// this device, and whether something plays there.
export function Players({ tvsOnly, value, onPick }) {
  const { devices: tvs, casts, off } = useTVs();
  const screens = useScreens().map((s) => ({ id: onScreen + s.id, name: s.name, about: aboutScreen(s) }));
  const devices = [...tvs, ...screens];
  // Chrome only asks for a TV right after a press, so its script comes first.
  const [ready, setReady] = useState(false);
  useEffect(() => { if (can('cast') && chrome()) load().then(() => setReady(true), () => {}); }, []);
  const pick = async (id) => {
    if (id !== fromChrome) { onPick(devices.find((d) => d.id === id) || (value?.id === id ? value : null), casts.some((c) => c.device.id === id)); return; }
    try {
      const name = await connectHere();
      if (!name) return;
      // seer casts to a TV it finds itself, as that goes on without this page.
      const known = tvs.find((d) => d.name === name && !d.id.startsWith('link-'));
      if (known) await letGo(true);
      onPick(known || { id: fromChrome, name });
    } catch (e) { toast(e.message, true); }
  };
  const chosen = value && (devices.find((d) => d.id === value.id) || (!isScreen(value) && tvs.find((d) => d.name === value.name)));
  const options = devices.map((d) => [d.id, d.name, d.about ?? aboutTV(d, casts)]);
  // One that isn't in the list now is still what Play goes to.
  if (value && !chosen) options.unshift([value.id === fromChrome ? 'chosen' : value.id, value.name]);
  if (!tvsOnly) options.unshift(['', w.thisDevice, w.browser]);
  if (ready) options.push([fromChrome, tvs.length ? w.anotherTV : w.findTV, w.chromeLooks]);
  const on = !value ? '' : chosen ? chosen.id : value.id === fromChrome ? 'chosen' : value.id;
  return (
    <>
      {options.length > 0 && <Choice label={w.playOn} options={options} value={on} onPick={(id) => (id === 'chosen' ? onPick(value) : pick(id))} />}
      {can('cast') && !off && !devices.length && !value && <p class="muted">{w.noTV}{needsHTTPS() && ` ${w.needsHTTPS}`}</p>}
      <OpenThere />
    </>
  );
}

let showRemote = () => {};
// onRemote is for the bars of the TVs, which have the remotes (remote.jsx).
export const onRemote = (fn) => { showRemote = fn; };

let open = () => {};
// openPlayers asks where to play. then runs once a TV is chosen.
export const openPlayers = (then) => open({ then });

// PlayersHost shows that question over any page.
export function PlayersHost() {
  const [asked, setAsked] = useState(null);
  const chosen = usePlayer();
  const { casts, devices } = useTVs();
  // While the TV of this browser plays, the list has that go on somewhere else.
  const on = chosen && casts.find((c) => c.play && !c.error && steers(c, devices));
  useEffect(() => { open = setAsked; return () => { open = () => {}; }; }, []);
  if (!asked) return null;
  const close = () => setAsked(null);
  if (on) {
    return (
      <Modal title={w.devices} about={[on.play.title, on.play.line].filter(Boolean).join(' ')} class="ask" onClose={close}>
        <Devices from={{ device: on.device.id }} onPick={close} />
        <Disconnect onDone={close} />
      </Modal>
    );
  }
  const pick = (to, plays) => {
    close();
    if (chosen?.id === fromChrome && to?.id !== fromChrome) letGo().catch(() => {});
    choosePlayer(to);
    if (to && asked.then) asked.then();
    else if (to && plays) showRemote(to.id);
    else toast(to ? fill(w.playsOnTV, { tv: to.name }) : w.playsHere);
  };
  return (
    <Modal title={w.choosePlayer} class="ask" onClose={close}>
      <Players tvsOnly={!can('watch')} value={chosen} onPick={pick} />
    </Modal>
  );
}

// Disconnect lets go of the TV, which plays on.
export function Disconnect({ onDone }) {
  const chosen = usePlayer();
  if (!chosen) return null;
  return (
    <button type="button" class="disconnect" onClick={() => { onDone(); choosePlayer(null); toast(w.playsHere); }}>{fill(w.disconnect, { tv: chosen.name })}</button>
  );
}

const playerLabel = (chosen) => (chosen ? fill(w.connectedTo, { tv: chosen.name }) : w.choosePlayer);

// PlayerItem is the same in the menu. onOpen comes before the question.
export function PlayerItem({ onOpen }) {
  const shown = useCanChoose();
  const chosen = usePlayer();
  if (!shown) return null;
  return (
    <button type="button" class="connect" aria-haspopup="dialog" onClick={() => { onOpen?.(); openPlayers(); }}>
      <Icon name={chosen ? 'casting' : 'cast'} size={20} /><span class="label">{playerLabel(chosen)}</span>
    </button>
  );
}

// PlayerButton is at the top right of Home, filled while Play goes to a TV.
export function PlayerButton() {
  const shown = useCanChoose();
  const chosen = usePlayer();
  if (!shown) return null;
  const label = playerLabel(chosen);
  return (
    <button type="button" class="icon plain player-button" aria-label={label} title={label} aria-haspopup="dialog" onClick={() => openPlayers()}>
      <Icon name={chosen ? 'casting' : 'cast'} size={28} />
    </button>
  );
}
