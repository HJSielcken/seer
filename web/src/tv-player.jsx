// The player of a TV that somebody plays on from another device: a page that Google
// Cast opens (web/tv), or the app on an LG TV (from-phone.jsx). They play the video,
// and this draws what is over it, the same as the player for who uses the app on the
// TV itself (player.jsx): the subtitles, the controls for the TV's remote, a button to
// skip the intro and the next episode while the credits run. seer sends what it needs
// for that along with the video, says it again when something changes, and does what
// this page can't (internal/play/own.go).
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { move } from './arrows.js';
import { Choice } from './choice.jsx';
import { Spinner } from './components.jsx';
import { Details, Slider, Subtitles, useAim } from './player-parts.jsx';
import { canMove, qualityOptions, trackName } from './playing.js';
import { placeSubtitle, readCues, screenBars, skipAt, skipLabel, skipShows, styled } from './screen.jsx';
import { fill, strings } from './strings.js';
import { Icon } from './icons.jsx';
import { lookOf } from './subtitle-look.js';
import { remoteKey } from './webos.js';

const countFrom = 10;
const words = strings.play;

let show = () => {}; // set by the page below
let video; // the element
let players; // plays, pauses and seeks
let say = () => {}; // tells seer something
let useTools = () => ({}); // the buttons to download a subtitle, where the page has them
let useTorrent = () => ({}); // how the torrent that plays does, and the choice of another one: the same
let Devices = null; // the list to go on on another device: the page of a Chromecast isn't signed in
let loaded = false; // whether there is a picture of the video that was asked for last

let playing = ''; // the address of the video, by which seer knows it
const ask = (action, control) => say('DO', { content: playing, action, ...control });
const holding = {}; // what you are still changing, by the action

// Google's player believes the playlist about where a piece of the video starts, and
// that can be off (internal/play/times.go). shift is how much later the video really
// is than video.currentTime says, for the subtitles. It is another one after every
// jump, and seer knows where the piece starts that the TV jumped to.
let shift = 0;
let from = ''; // the folder of the video, when it comes in pieces
async function lookAtTime() {
  const folder = from;
  if (!folder) return;
  try {
    const r = await fetch(`${folder}times`);
    if (r.status !== 200) return;
    const t = await r.json();
    if (folder !== from) return;
    const now = video.currentTime, { buffered } = video;
    for (let i = 0; i < buffered.length; i += 1) {
      const says = buffered.start(i);
      if (now < says - .5 || now > buffered.end(i) + .5) continue;
      // It starts somewhere else when the TV has let go of the first pieces.
      if (Math.min(Math.abs(says - t.planned), Math.abs(says - t.real)) > 1) return;
      const next = t.real - says;
      if (Math.abs(next - shift) > .005 || !shift) say('SHIFT', { content: playing, ...t, says, shift: next });
      shift = next;
      return;
    }
  } catch { /* the subtitles stay as they were */ }
}

// connect tells which element the video is in, and what plays it.
export function connect(to) {
  ({ video, players, say, useTools = useTools, useTorrent = useTorrent, Devices = null } = to);
  video.addEventListener('loadeddata', () => { loaded = true; });
  for (const e of ['loadeddata', 'seeked', 'playing']) video.addEventListener(e, lookAtTime);
}

const at = (origin, address) => { const u = new URL(address, location.href); return origin + u.pathname + u.search; };

// begin shows another video: media is what seer sent, as Google's player gets it, and
// origin where it comes from. folder is that of a video in pieces, on a TV that can be
// wrong about the time.
export function begin(media, origin, folder = '') {
  loaded = false;
  playing = media.contentId;
  shift = 0;
  from = folder;
  Object.keys(holding).forEach((k) => { holding[k].stop(); delete holding[k]; });
  show({
    ...media.customData, content: media.contentId, origin, title: media.metadata?.title || '', line: media.metadata?.subtitle || '',
    duration: media.duration || 0, stayed: false,
  });
}

// hear takes in what seer says while it plays.
export function hear(data) {
  if (data.type === 'SHOW') show((p) => p && {
    ...p, subtitles: holding.delay ? p.subtitles : data.subtitles || [], subtitle: holding.tracks ? p.subtitle : data.subtitle, style: holding.style ? p.style : data.style,
  });
  if (data.type === 'STAY') show((p) => p && { ...p, stayed: true });
}

// useVideo follows the video: often enough for text, but the page only draws
// again when something on it changes.
function useVideo(pick, deps) {
  const [got, setGot] = useState(() => pick(video));
  useEffect(() => {
    const look = () => setGot(pick(video));
    look();
    const t = setInterval(look, 100);
    return () => clearInterval(t);
  }, deps);
  return got;
}

function useCues(p) {
  const [cues, setCues] = useState([]);
  const track = p.subtitles?.find((t) => t.index === p.subtitle && !t.image);
  const url = track?.url;
  const from = url && at(p.origin, url);
  const on = useRef(); // the old text stays until the new one is there
  useEffect(() => {
    const which = `${p.content} ${p.subtitle}`;
    if (!from || on.current !== which) setCues([]);
    on.current = which;
    if (!from) return;
    return readCues(from, track.live, setCues, () => {});
  }, [from]);
  return cues;
}

function Subtitle({ p, lift, example }) {
  const ref = useRef();
  const cues = useCues(p);
  const [height, setHeight] = useState(0);
  const delay = p.subtitles?.find((t) => t.index === p.subtitle)?.delay || 0;
  const said = useVideo((v) => {
    const now = v.currentTime + shift - delay;
    return cues.filter((c) => now >= c.from && now < c.to).map((c) => c.text).join('\n');
  }, [cues, delay]);
  const text = said || (example ? words.example : '');
  const box = { width: innerWidth, height: innerHeight };
  const size = Math.max(11, box.height * 0.048 * (p.style.size / 100));
  useLayoutEffect(() => { setHeight(ref.current ? (ref.current.offsetHeight / box.height) * 100 : 0); }, [text, size, p.style.font, p.style.background]);
  if (!text) return null;
  const bottom = Math.max(placeSubtitle(p.style, height, screenBars(box, video, p.bars, false, p)), lift);
  const look = lookOf(p.style, size);
  return <div class="sub-text" ref={ref} style={{ ...look.text, bottom: `${bottom}%` }}><span style={look.box}>{styled(text)}</span></div>;
}

// UpNext counts down to the next episode, which seer starts. It waits while the
// video is paused.
function UpNext({ p, paused, onStay }) {
  const [left, setLeft] = useState(countFrom);
  const [asked, setAsked] = useState(0);
  const go = () => { setLeft(0); setAsked(asked + 1); say('NEXT', { content: p.content }); };
  useEffect(() => {
    if (paused && left) return;
    // Asking again is for when seer was away for a moment.
    const t = setTimeout(() => { if (left > 1) setLeft(left - 1); else go(); }, left ? 1000 : 5000);
    return () => clearTimeout(t);
  }, [paused, left, asked]);
  return (
    <div class="up-next">
      <span class="small">{left ? fill(words.nextIn, { n: left }) : words.startingNow}</span>
      <strong>{p.next.title}</strong>
      <div class="actions"><button type="button" class="solid" onClick={go}>{words.playNow}</button><button type="button" onClick={onStay}>{words.notNow}</button></div>
    </div>
  );
}

// ---------------------------------------------------------------- the remote of the TV

// Not every TV passes on the same buttons, or any. seer logs each one the first
// time, as there is no other way to find out.
const told = new Set();
const isOK = (e) => e.key === 'Enter' || e.key === 'Select' || e.keyCode === 23;
const isBack = (e) => remoteKey(e) === 'Back' || ['Escape', 'Backspace', 'BrowserBack'].includes(e.key);

// Before there is a picture only Back does something.
const waits = (e) => { if (!isBack(e)) return false; if (!e.repeat) ask('stop'); return true; };
let onRemote = waits; // set by Playing: whether it did something with a button
export function onKey(e) {
  const name = `${e.key} ${e.keyCode}`;
  if (!told.has(name) && told.size < 40) { told.add(name); say('KEY', { key: name }); }
  if (onRemote(e) || !/^Arrow/.test(e.key)) return;
  // What is left changes the Stepper you are at, or goes from button to button as
  // in the app for LG TVs.
  const steps = document.activeElement?.closest('.stepper');
  if (steps && /Left|Right/.test(e.key)) steps.querySelectorAll('button')[e.key === 'ArrowLeft' ? 0 : 1]?.click(); else move(e.key);
}

// Loading is there until the first picture of the video, which can take a while.
function Loading({ p }) {
  const [failed, setFailed] = useState('');
  return (
    <div class="tv-loading">
      {p.backdrop && failed !== p.backdrop && <img src={p.backdrop} alt="" onError={() => setFailed(p.backdrop)} />}
      <div class="tv-shade" />
      <img class="tv-mark" src={logo} alt="" />
      <div class="tv-about">
        <strong>{p.title}</strong>{p.line && <span>{p.line}</span>}
        <i><b /></i><span>{words.startingNow}</span>
      </div>
    </div>
  );
}

const Watching = ({ p }) => (useVideo(() => loaded, [p.content]) ? <Playing p={p} /> : <Loading p={p} />);

const player = { get current() { return video; } };
const page = 1080; // the height that webos.css is made for: not every TV has that many pixels for a page

// Playing has the controls of the player in the web app on an LG TV (player.jsx).
function Playing({ p }) {
  const paused = useVideo((v) => v.paused, []);
  const waiting = useVideo((v) => v.readyState < 3 && !v.ended, []);
  const now = useVideo((v) => Math.floor(v.currentTime), []);
  const ended = useVideo((v) => v.ended, []);
  const buffered = useVideo((v) => {
    for (let i = 0; i < v.buffered.length; i++) if (v.buffered.start(i) <= v.currentTime + 1 && v.buffered.end(i) >= v.currentTime) return Math.floor(v.buffered.end(i));
    return 0;
  }, []);
  const [panel, setPanel] = useState(''); // subtitles, options, devices or details
  const [tab, setTab] = useState('choose'); // of the subtitles
  const [active, setActive] = useState(true); // the controls show
  const [away, setAway] = useState(false); // Back put them away, also while the video is paused
  const [past, setPast] = useState(''); // why the button to skip this part went: 'time' or 'back'

  const seek = (t) => players.seek(Math.min(Math.max(0, t), Math.max(0, p.duration - 1)));
  const skip = (n) => seek(video.currentTime + n);
  const toggle = () => { if (video.paused) players.play(); else players.pause(); };
  const [aim, steer] = useAim(player, seek, p.duration);
  const next = () => say('NEXT', { content: p.content });
  const stay = () => { say('STAYED', { content: p.content }); show((was) => was && { ...was, stayed: true }); };

  // The controls go away while nothing happens. The phone wakes them too.
  const hiding = useRef();
  const wake = () => {
    setActive(true);
    setAway(false);
    clearTimeout(hiding.current);
    hiding.current = setTimeout(() => { if (!video.paused) setActive(false); }, 5000);
  };
  const awayAt = useRef(0); // pressing Back moves the pointer, which shouldn't bring them back at once
  const putAway = () => { clearTimeout(hiding.current); awayAt.current = Date.now(); setActive(false); setAway(true); };
  useEffect(() => { wake(); return () => clearTimeout(hiding.current); }, [paused, panel, p.content]);
  useEffect(() => { video.addEventListener('seeked', wake); return () => video.removeEventListener('seeked', wake); }, []);
  useEffect(() => { setPanel(''); }, [p.content]);

  // The intro to skip, or the next episode as soon as the credits begin.
  const part = ended ? null : skipAt(p, now);
  const skippable = !panel || panel === 'details' ? part : null;
  useEffect(() => { setPast(''); }, [part?.start]);
  useEffect(() => {
    if (!part || paused || past) return;
    const t = setTimeout(() => setPast('time'), skipShows);
    return () => clearTimeout(t);
  }, [part?.start, paused, past]);
  const offered = !!skippable?.last && !p.stayed;
  const dismiss = offered ? stay : skippable && !skippable.last && !past ? () => setPast('back') : null;
  const shown = active || (paused && !away) || (!!panel && panel !== 'details'); // details can stay while you watch

  // The same as in player.jsx: while the controls are away, left and right go
  // through the video and up and down bring them back. Back leaves in steps.
  onRemote = (e) => {
    const on = document.activeElement, name = remoteKey(e), line = !!on?.closest('.timeline');
    const way = { ArrowLeft: -1, ArrowRight: 1, Rewind: -1, Forward: 1 }[name || e.key];
    if (isBack(e)) {
      if (e.repeat) return true;
      if (dismiss) dismiss(); else if (panel) setPanel(''); else if (shown) putAway(); else ask('stop');
      return true;
    }
    if (name) {
      if (way) steer(way, e.repeat); else if (name === 'PlayPause') toggle(); else if (name === 'Play') players.play(); else if (name === 'Pause') players.pause(); else ask('stop');
      wake();
      return true;
    }
    if (e.key === ' ' && !ended) { wake(); if (!e.repeat) toggle(); return true; } // of a keyboard: whichever button you are at
    const button = on?.matches('button') && !on.closest('[inert]') ? on : null;
    if (isOK(e)) {
      wake();
      if (e.repeat) return true;
      if (button) button.click(); else if (!panel || panel === 'details') toggle();
      return true;
    }
    if (!/^Arrow/.test(e.key)) return false;
    wake();
    if (panel && panel !== 'details') return false;
    if (way && (line || (!shown && !on?.closest('.up-next')))) { steer(way, e.repeat); return true; }
    return !shown && !on?.closest('.up-next');
  };
  useEffect(() => () => { onRemote = waits; }, []);

  // What seer has to do. A row of presses goes as one, and until then what seer
  // says is older than what you see.
  const change = (action, more, control, wait = 400) => {
    show((was) => was && { ...was, ...more });
    holding[action]?.stop();
    const t = setTimeout(() => { delete holding[action]; ask(action, control); }, wait);
    holding[action] = { stop: () => clearTimeout(t) };
  };
  const track = p.subtitles?.find((t) => t.index === p.subtitle);
  const pickSubtitle = (subtitle) => {
    const to = p.subtitles.find((t) => t.index === subtitle);
    document.querySelector('.player-panel')?.scrollTo(0, 0);
    if (to?.image || track?.image) ask('tracks', { subtitle }); // the video starts again
    else change('tracks', { subtitle }, { subtitle }, 0);
  };
  const goesOn = useRef(false); // once the dialog over the picture closes
  const tools = useTools({
    p, track, changed: (what) => ask('subtitles', what),
    onOpen: () => { goesOn.current = !video.paused; players.pause(); },
    onClose: () => { if (goesOn.current) players.play(); },
  });
  const torrent = useTorrent({
    p, change: (id) => ask('torrent', { stream: id }),
    onOpen: () => { goesOn.current = !video.paused; players.pause(); },
    onClose: () => { if (goesOn.current) players.play(); },
  });
  const setDelay = (delay) => change('delay', { subtitles: p.subtitles.map((t) => (t === track ? { ...t, delay } : t)) }, { subtitle: p.subtitle, delay });

  const pauses = paused ? words.play : words.pause;
  const names = { subtitles: words.subtitles, options: p.stream ? strings.stream.options : words.options, details: words.details, devices: words.devices };
  const tabbed = panel === 'subtitles' && p.subtitles?.length > 0;
  const close = <button type="button" class="icon plain" aria-label="Close" onClick={() => setPanel('')}><Icon name="x" /></button>;
  const button = (name, icon, does, size = 24, more = '') => <button type="button" class={`icon plain ${more}`} aria-label={name} onClick={does}><Icon name={icon} size={size} /></button>;
  const opens = (icon, which) => button(names[which], icon, () => { setTab('choose'); setPanel(panel === which ? '' : which); });
  const frames = panel === 'details' && video.getVideoPlaybackQuality?.();

  // The pointer of an LG remote does the same as in player.jsx.
  const tap = (e) => {
    if (e.target.closest('button, input, .player-panel, .up-next')) return;
    if (panel) setPanel(''); else if (e.target.closest('.player-top, .player-foot')) return; else { wake(); toggle(); }
  };
  const point = () => { if (Date.now() - awayAt.current > 1500) wake(); };

  return (
    <>
    {tools.dialog}{torrent.dialog}
    <div class={`player ${shown ? '' : 'idle'}`} onClick={tap} onPointerMove={point}>
      {p.style && <Subtitle p={p} lift={shown && panel !== 'subtitles' ? (240 / page) * 100 : 0} example={panel === 'subtitles' && (canMove(track) || (!track && tab !== 'choose'))} />}
      <div class="tv-over" style={{ zoom: innerHeight / page }}>
        {waiting && <div class="player-wait"><Spinner /></div>}
        <div class="player-top" inert={!shown}>
          {button('Back', 'left', () => ask('stop'), 26)}
          <div class="grow"><strong>{p.title}</strong>{p.line && <span class="small">{p.line}</span>}</div>
          {p.details && opens('info', 'details')}
          {Devices && opens('devices', 'devices')}
        </div>
        {!ended && (
          <div class={`player-foot ${panel === 'subtitles' ? 'away' : ''}`} inert={!shown || panel === 'subtitles'}>
            <Slider value={aim ?? now} max={p.duration} buffered={buffered} onChange={seek} />
            <div class="player-buttons">
              {button(words.back10, 'back10', () => skip(-10), 26)}
              {button(pauses, paused ? 'play' : 'pause', toggle, 32, 'big')}
              {button(words.on30, 'on30', () => skip(30), 26)}
              {p.next && button(`Next: ${p.next.title}`, 'skip', next)}
              <span class="grow" />
              {canMove(track) && button(strings.tv.subtitleDelay, 'clock', () => { setTab('adjust'); setPanel('subtitles'); })}
              {p.subtitles && opens('subtitle', 'subtitles')}
              {(p.stream ? torrent.line || p.audioTracks?.length > 1 || p.qualities?.length > 1 : p.qualities) && opens('tune', 'options')}
            </div>
          </div>
        )}
        {panel && (
          <div class={`player-panel ${panel === 'details' ? 'watching' : ''}`} role="dialog" aria-label={names[panel]}>
            {!tabbed && <div class="player-panel-head"><h2>{names[panel]}</h2>{close}</div>}
            {panel === 'subtitles' && (
              <Subtitles p={p} value={p.subtitle} tab={tab} onTab={setTab} onPick={pickSubtitle} tools={tools.buttons} close={tabbed && close} style={p.style} delay={track?.delay || 0}
                onChange={(style) => change('style', { style }, { style })} onDelay={setDelay} />
            )}
            {panel === 'options' && (
              <>
                {torrent.line}
                {p.audioTracks?.length > 1 && <><h3>Sound</h3><Choice label="Sound" options={p.audioTracks.map((t) => [t.index, trackName(t)])} value={p.audio} onPick={(audio) => { ask('tracks', { audio }); setPanel(''); }} /></>}
                {(!p.stream || p.qualities?.length > 1) && <><h3>Quality</h3>
                <Choice label="Quality" options={qualityOptions(p)} value={p.quality} onPick={(quality) => { ask('tracks', { quality }); setPanel(''); }} /></>}
              </>
            )}
            {panel === 'devices' && <Devices onPick={() => setPanel('')} />}
            {panel === 'details' && <Details p={p} more={[
              ['Shown as', video.videoWidth > 0 && `${video.videoWidth}x${video.videoHeight}`],
              ['Ready', `${Math.max(0, buffered - now)} seconds ahead`],
              ['Frames', frames && frames.totalVideoFrames > 0 && `${frames.droppedVideoFrames} of ${frames.totalVideoFrames} skipped`],
            ]} />}
          </div>
        )}
        {offered
          ? <UpNext key={p.content} p={p} paused={paused} onStay={stay} />
          : skippable && !skippable.last && (!past || (past === 'time' && shown)) && <button type="button" class="player-skip" onClick={() => { wake(); seek(skippable.end); }}><Icon name="skip" size={16} />{skipLabel(skippable)}</button>}
      </div>
    </div>
    </>
  );
}

export function Screen() {
  const [p, setP] = useState(null);
  show = setP;
  useEffect(() => () => { show = () => {}; }, []);
  if (p) return <Watching p={p} />;
  return <div class="tv-nothing"><img src={logo} alt="" /><strong>seer</strong></div>;
}

const logo = `data:image/svg+xml,${encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="4 8 24 16"><path d="M4 16s4.5-8 12-8 12 8 12 8-4.5 8-12 8S4 16 4 16z" fill="#ffe24a"/><circle cx="16" cy="16" r="4.5" fill="#000"/></svg>')}`;
