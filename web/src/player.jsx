// The player: a video over the whole window, with seer's own controls and
// subtitles.
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { api, can } from './api.js';
import { Choice } from './choice.jsx';
import { castHere, chrome, load, needsHTTPS } from './chromecast.js';
import { toast } from './dialog.jsx';
import { Icon } from './icons.jsx';
import { canMove, choices, cleanDelay, clock, delayText, filled, howSent, placeSubtitle, qualityNames, remember, showPlaying, skipAt, skipLabel, spoken, stepDelay, trackName, useTVs, usualStyle } from './playing.js';
import { parseVTT, positionAt, screenBars, skipShows, styled } from './screen.jsx';
import { Seg, Spinner } from './components.jsx';
import { chosen, lookOf, lookOptions, other, usualLook } from './subtitle-look.js';
import { useSubtitleTools } from './subtitle-tools.jsx';
import { bitRate } from './format.js';
import { deviceName } from './device.js';
import { fill as fillIn, strings } from './strings.js';
import { onTV, remoteKey, tvPlayer } from './webos.js';

// ---------------------------------------------------------------- what this browser plays

const firefox = /firefox|fxios/i.test(navigator.userAgent);
const Source = window.ManagedMediaSource || window.MediaSource;
const plays = (type) => !!Source?.isTypeSupported?.(type) || (!Source && !!document.createElement('video').canPlayType(type));

function thisDevice() {
  const video = { h264: 'avc1.640028', hevc: 'hvc1.2.4.L153.B0', av1: 'av01.0.08M.10', vp9: 'vp09.00.40.08' };
  const audio = { aac: 'mp4a.40.2', mp3: 'mp4a.69', opus: 'opus', flac: 'flac', ac3: 'ac-3', eac3: 'ec-3' };
  const pick = (all, kind) => Object.keys(all).filter((k) => plays(`${kind}/mp4; codecs="${all[k]}"`));
  return {
    name: deviceName(),
    containers: ['mp4', plays('video/webm; codecs="vp9,opus"') && 'webm'].filter(Boolean),
    video: pick(video, 'video'), audio: pick(audio, 'audio'),
    // Firefox shows HDR in the wrong colours.
    hdr: !firefox && matchMedia('(dynamic-range: high)').matches,
  };
}

// attach gives a video to the element and returns how to take it away.
// failed(message) is called when it can't go on. own is for a browser that reads
// playlists itself: LG's player does, and hls.js is what is left when that fails.
async function attach(video, p, failed, own) {
  const native = () => {
    video.src = p.url;
    const at = () => { video.currentTime = p.position; };
    if (p.position) video.addEventListener('loadedmetadata', at, { once: true });
    const error = () => failed(video.error?.message || 'This browser can\'t play the video.');
    video.addEventListener('error', error);
    return () => { video.removeEventListener('error', error); video.removeEventListener('loadedmetadata', at); video.removeAttribute('src'); video.load(); };
  };
  if (p.direct || own) return native();
  const { default: Hls } = await import('hls.js/light');
  if (!Hls.isSupported()) return native(); // Safari on an iPhone reads playlists itself
  const hls = new Hls({
    startPosition: p.position || 0, maxBufferLength: 40, backBufferLength: 60,
    // Jellyfin can take a while before the first piece of a conversion is there.
    fragLoadPolicy: { default: { maxTimeToFirstByteMs: 120000, maxLoadTimeMs: 180000, timeoutRetry: { maxNumRetry: 3, retryDelayMs: 500, maxRetryDelayMs: 4000 }, errorRetry: { maxNumRetry: 5, retryDelayMs: 1000, maxRetryDelayMs: 8000 } } },
  });
  let mended = 0;
  hls.on(Hls.Events.ERROR, (_, e) => {
    if (!e.fatal) return;
    if (e.type === Hls.ErrorTypes.MEDIA_ERROR && Date.now() - mended > 10000) { mended = Date.now(); hls.recoverMediaError(); return; }
    failed(e.type === Hls.ErrorTypes.NETWORK_ERROR ? 'The video stopped coming.' : 'This browser can\'t play the video.');
  });
  hls.loadSource(p.url);
  hls.attachMedia(video);
  return () => hls.destroy();
}

// ---------------------------------------------------------------- subtitles

// useCues reads the subtitle that is on.
function useCues(p, index) {
  const [cues, setCues] = useState([]);
  const track = p?.subtitles.find((t) => t.index === index);
  useEffect(() => {
    setCues([]);
    if (!track?.url) return;
    const stop = new AbortController();
    fetch(track.url, { signal: stop.signal })
      .then(async (res) => { if (!res.ok) throw 0; setCues(parseVTT(await res.text())); })
      .catch(() => { if (!stop.signal.aborted) toast('Jellyfin did not send the subtitle.', true); });
    return () => stop.abort();
  }, [track?.url]);
  return cues;
}

// findBars looks for black bars in the video itself. One frame can be dark, so
// it takes the least it saw in a number of frames that aren't.
function findBars() {
  const canvas = document.createElement('canvas');
  canvas.width = 32; canvas.height = 180;
  const g = canvas.getContext('2d', { willReadFrequently: true });
  let seen = 0, top = 180, bottom = 180;
  return (video) => {
    if (seen >= 6 || !video.videoWidth || video.readyState < 2) return null;
    let d;
    try { g.drawImage(video, 0, 0, 32, 180); d = g.getImageData(0, 0, 32, 180).data; } catch { seen = 6; return null; }
    const bright = (y) => { let m = 0; for (let x = 0; x < 32; x++) { const i = (y * 32 + x) * 4; m = Math.max(m, d[i], d[i + 1], d[i + 2]); } return m > 28; };
    let a = 0, b = 0;
    while (a < 90 && !bright(a)) a++;
    while (b < 90 && !bright(179 - b)) b++;
    if (a + b > 110) return null; // too dark to tell
    top = Math.min(top, a); bottom = Math.min(bottom, b);
    // A strip of a line or two is an uneven edge, not a bar.
    return ++seen < 6 ? null : { top: top > 4 ? top / 1.8 : 0, bottom: bottom > 4 ? bottom / 1.8 : 0 };
  };
}

function Subtitle({ text, style, bars, box, lift, onMove }) {
  const ref = useRef();
  const [height, setHeight] = useState(0);
  // On a phone that stands up the picture is small, and so is its text.
  const size = Math.max(11, Math.min(box.height, box.width * 0.5625) * 0.048 * (style.size / 100));
  useLayoutEffect(() => { setHeight(ref.current ? (ref.current.offsetHeight / box.height) * 100 : 0); }, [text, size, style.font, style.background, box.height, box.width]);
  if (!text) return null;
  const look = lookOf(style, size);
  const drag = (e) => {
    e.stopPropagation();
    const from = e.clientY, was = placeSubtitle(style, height, bars);
    const move = (m) => onMove(positionAt(was + ((from - m.clientY) / box.height) * 100, bars), false);
    const up = (m) => {
      removeEventListener('pointermove', move); removeEventListener('pointerup', up); removeEventListener('pointercancel', up);
      if (Math.abs(m.clientY - from) > 3) onMove(null, true);
    };
    addEventListener('pointermove', move); addEventListener('pointerup', up); addEventListener('pointercancel', up);
  };
  return (
    <div class="sub-text" ref={ref} style={{ ...look.text, bottom: `${Math.max(placeSubtitle(style, height, bars), lift)}%` }}
      onPointerDown={drag} onClick={(e) => e.stopPropagation()}><span style={look.box}>{styled(text)}</span></div>
  );
}

// Stepper makes something less or more. With a remote it is one thing to go to,
// where left and right change it.
function Stepper({ label, value, less, more, onLess, onMore, icons = ['minus', 'plus'] }) {
  const slides = onTV && {
    role: 'slider', tabIndex: 0, 'aria-label': label, 'aria-valuetext': value,
    onKeyDown: (e) => {
      const does = { ArrowLeft: onLess, ArrowRight: onMore }[e.key];
      if (does) { e.preventDefault(); does(); }
    },
  };
  const button = (name, icon, does) => <button type="button" class="icon" tabIndex={onTV ? -1 : undefined} aria-label={name} title={name} onClick={does}><Icon name={icon} /></button>;
  return (
    <div class="stepper" {...slides}>
      <span class="grow">{label}</span>
      {button(less, onTV ? 'left' : icons[0], onLess)}
      <output>{value}</output>
      {button(more, onTV ? 'right' : icons[1], onMore)}
    </div>
  );
}

// SubtitleStyle is the look of subtitles, or, with adjust, their size and place and
// the delay of the one that is on. They are apart because together they don't fit on
// a phone that lies down.
function SubtitleStyle({ adjust, style, delay, onChange, onDelay }) {
  const words = strings.play;
  const set = (more) => onChange({ ...style, ...more });
  const timing = delay === null
    ? <div class="stepper"><span class="grow">{words.delay}</span><span class="small muted">{words.delayOff}</span></div>
    : <Stepper label={words.delay} value={delayText(delay)} less={words.earlier} more={words.later}
      onLess={() => onDelay(cleanDelay(delay - stepDelay))} onMore={() => onDelay(cleanDelay(delay + stepDelay))} />;
  const usual = (more) => <button type="button" class="small plain" onClick={more}>{words.usual}</button>;
  if (!adjust) return (
    <div class="sub-style">
      {lookOptions.map(([key, label, all]) => (
        <Stepper key={key} label={label} value={all[chosen(style, key, all)].label} icons={['left', 'right']}
          less={fillIn(words.optionBefore, { what: label })} more={fillIn(words.optionAfter, { what: label })}
          onLess={() => set({ [key]: other(style, key, all, -1) })} onMore={() => set({ [key]: other(style, key, all, 1) })} />
      ))}
      {usual(() => set(usualLook))}
    </div>
  );
  return (
    <div class="sub-style">
      {onTV && timing /* what you come for while you watch */}
      <Stepper label={words.size} value={`${style.size}%`} less={words.smaller} more={words.bigger}
        onLess={() => set({ size: Math.max(50, style.size - 10) })} onMore={() => set({ size: Math.min(300, style.size + 10) })} />
      <Stepper label={words.height} value={`${style.position}%`} less={words.lower} more={words.higher} icons={['down', 'up']}
        onLess={() => set({ position: Math.max(0, style.position - 2) })} onMore={() => set({ position: Math.min(90, style.position + 2) })} />
      {!onTV && timing}
      {usual(() => { set({ size: usualStyle.size, position: usualStyle.position }); if (delay) onDelay(0); })}
    </div>
  );
}

// Subtitles are the choice of one and, beside it, how it looks: a file can have
// so many that nobody finds what is above or below them. tools are the buttons to
// download one and to take out its tags, and close is a button beside the tabs.
export function Subtitles({ p, value, tab, onTab, onPick, tools, close, ...looks }) {
  const words = strings.play;
  if (!p.subtitles.length) return <><p class="muted">{words.noSubtitles}</p>{tools}</>;
  const track = p.subtitles.find((t) => t.index === value);
  return (
    <>
      <div class="sub-tabs"><Seg label={words.subtitles} options={[['choose', words.choose], ['adjust', words.adjust], ['looks', words.looks]]} value={tab} onChange={onTab} />{close}</div>
      {tab === 'choose' && tools}
      {tab === 'choose' && <Choice label={words.subtitles} options={subtitleOptions(p)} value={value} onPick={onPick} />}
      {tab !== 'choose' && (track?.image ? <p class="muted">{words.noLooks}</p> : <SubtitleStyle {...looks} adjust={tab === 'adjust'} delay={track ? looks.delay : null} />)}
    </>
  );
}

// playOnTV plays something on a TV of seer's list and tells when that goes wrong.
export async function playOnTV(tv, request) {
  try {
    await api.post('/cast', { device: tv.id, ...request });
    toast(`Playing on ${tv.name}.`);
    return true;
  } catch (e) { toast(e.message, true); return false; }
}

// TVChoice lists the TVs of seer, and lets Chrome look for another. request
// gives what to play there.
export function TVChoice({ request, onPick, onPlaying }) {
  const { devices } = useTVs();
  // Chrome only asks for a TV right after a press, so its script comes first.
  const [ready, setReady] = useState(false);
  useEffect(() => { if (chrome()) load().then(() => setReady(true), () => {}); }, []);
  const pick = async (id) => {
    onPick();
    if (id !== 'chrome') {
      if (await playOnTV(devices.find((d) => d.id === id), request())) onPlaying?.();
      return;
    }
    try {
      const name = await castHere(request());
      if (!name) return;
      toast(`Playing on ${name}.`);
      onPlaying?.();
    } catch (e) { toast(e.message, true); }
  };
  const options = devices.map((d) => [d.id, d.name, d.model]);
  if (ready) options.push(['chrome', devices.length ? 'Another TV' : 'Find a TV', 'Chrome looks for TVs near this device']);
  return (
    <>
      {options.length > 0 && <Choice label="TV" options={options} onPick={pick} />}
      {!devices.length && !ready && <p class="muted">No TV found.{needsHTTPS() && ' Chrome can look for one when you open seer at an https address.'}</p>}
    </>
  );
}

const subtitleOptions = (p) => [[-1, 'Off'], ...p.subtitles.map((t) => [t.index, trackName(t), t.image ? 'Goes into the picture, which converts it' : ''])];

// Details tells what is in the file, what is sent and why that differs. more
// are rows for this screen alone.
export function Details({ p, more = [] }) {
  const { file, sent, reasons } = p.details;
  const both = (name, a, b) => a && [name, a === b || !b ? a : <>{a}<br /><span class="becomes">becomes {b}</span></>];
  const rows = [
    ['Why', reasons.length > 0 && [...new Set(reasons.map((r) => r.text))].map((t) => <span key={t} class="block">{t}.</span>)],
    both('Picture', file.video, sent.video), both('Sound', file.audio, sent.audio),
    both('File', file.container, sent.container), both('Bit rate', bitRate(file.bitrate), bitRate(sent.bitrate)), ...more,
  ].filter((r) => r && r[1]);
  return (
    <div class="play-details">
      <p>{howSent(p)}</p>
      <dl>{rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>
    </div>
  );
}

// Slider is the time line.
export function Slider({ value, max, buffered = 0, onChange, onHold }) {
  const [held, setHeld] = useState(null);
  const now = held ?? value;
  const letGo = () => { if (held !== null) { onChange(held); setHeld(null); onHold?.(false); } };
  return (
    <div class="timeline">
      <span>{clock(now)}</span>
      <input type="range" min={0} max={Math.max(1, Math.floor(max))} step={1} value={now} aria-label="Position" aria-valuetext={`${spoken(now)} of ${spoken(max)}`}
        style={{ '--at': `${(now / Math.max(1, max)) * 100}%`, '--ready': `${(buffered / Math.max(1, max)) * 100}%` }}
        onInput={(e) => { setHeld(Number(e.currentTarget.value)); onHold?.(true); }} onChange={letGo} onPointerUp={letGo} />
      <span>{clock(max)}</span>
    </div>
  );
}

// ---------------------------------------------------------------- the player

// On a phone the player opens over the whole screen, on its side.
const onPhone = () => matchMedia('(hover: none) and (pointer: coarse)').matches && Math.min(window.screen.width, window.screen.height) < 600;

// The whole page, so the next episode stays on the whole screen.
async function fillScreen() {
  await document.documentElement.requestFullscreen({ navigationUI: 'hide' });
  await window.screen.orientation?.lock?.('landscape');
}

// How much of the height of the screen a swipe takes to go from dark to bright,
// or from silent to loud.
const swipePart = 0.7;

// What goes along to the next episode: how bright the picture is.
let onward = null;

export function Player({ mediaId, season, episode, at }) {
  const video = useRef(), screen = useRef();
  const [p, setP] = useState(null); // the playback
  const [error, setError] = useState('');
  const [state, setState] = useState({ paused: true, waiting: true, time: 0, buffered: 0, volume: 1, muted: false });
  const [panel, setPanel] = useState(''); // subtitles, options, details or tv
  const [tab, setTab] = useState('choose'); // of the subtitles
  const [active, setActive] = useState(true); // the controls show
  const [away, setAway] = useState(false); // Back on a remote put them away, also while the video is paused
  const awayAt = useRef(0); // pressing Back moves the pointer of an LG remote, which shouldn't bring them back at once
  const [box, setBox] = useState({ width: innerWidth, height: innerHeight });
  const [style, setStyle] = useState(usualStyle);
  const [bars, setBars] = useState({ top: 0, bottom: 0 });
  const [subtitle, setSubtitle] = useState(-1);
  const [ended, setEnded] = useState(false);
  const [full, setFull] = useState(!!document.fullscreenElement);
  const [declined, setDeclined] = useState(false); // the next episode, during these credits
  const [past, setPast] = useState(''); // why the button to skip this part went: 'time' or 'back'
  const [fill, setFill] = useState(filled);
  const [bright, setBright] = useState(() => onward ?? 1);
  const [level, setLevel] = useState(null); // what a swipe changes now
  const { devices } = useTVs();
  const less = useRef(0); // on an LG TV: how often its player turned this video down
  const now = useRef({}); // what callbacks need of the latest state
  Object.assign(now.current, { p, subtitle, style, bars, bright });

  const back = () => { if (history.length > 1) history.back(); else location.hash = `#/media/${mediaId}`; };
  const go = (n) => { now.current.next = true; onward = now.current.bright; location.replace(`#/watch/${mediaId}/${n.season}/${n.episode}`); };

  const delaying = useRef(Promise.resolve()); // the delay that is being saved

  // start asks for the video, at first or because something else is wanted.
  const start = async (more = {}) => {
    const old = now.current.p;
    setError(''); setEnded(false); setState((s) => ({ ...s, waiting: true }));
    try {
      await delaying.current; // or the new one still has the old delay
      const wish = old ? { audio: old.audio < 0 ? undefined : old.audio, subtitle: now.current.subtitle, quality: old.quality, position: video.current.currentTime || old.position } : { ...choices(), position: at };
      const next = await api.quiet('POST', '/play', { mediaId, season, episode, device: onTV ? await tvPlayer(less.current > 0) : thisDevice(), ...wish, ...more });
      if (now.current.gone) { api.quiet('POST', `/play/${next.id}/stop`, {}).catch(() => {}); return; }
      if (old) api.quiet('POST', `/play/${old.id}/stop`, {}).catch(() => {});
      now.current.last = { position: next.position, paused: true };
      setP(next); setSubtitle(next.subtitle); setStyle(next.style); setBars(next.bars);
    } catch (e) { setError(e.message); }
  };
  useEffect(() => {
    start();
    // Loading the page again goes on from where you are, not from here.
    if (at !== undefined) history.replaceState(null, '', location.hash.split('?')[0]);
  }, []);

  // The video of this playback.
  const retried = useRef(0);
  useEffect(() => {
    if (!p) return;
    let done = false, detach;
    const failed = (text) => {
      if (done) return;
      if (onTV && less.current < 2) { less.current++; start(); return; }
      // seer may have restarted, or the computer slept: once again from here.
      if (Date.now() - retried.current > 60000) { retried.current = Date.now(); start(); return; }
      setError(text);
    };
    attach(video.current, p, failed, onTV && less.current < 2).then((d) => { if (done) d(); else { detach = d; video.current.play().catch(() => {}); } }, () => failed('The player did not load. Check your connection.'));
    return () => { done = true; detach?.(); };
  }, [p?.id]);

  // Telling seer where it is, so it goes on from there on any screen.
  const tell = (stop, keepalive) => {
    const { p } = now.current, v = video.current;
    // The element is gone already when you leave.
    if (v?.readyState) now.current.last = { position: v.currentTime, paused: v.paused };
    const body = now.current.last;
    if (!p || !body) return;
    if (keepalive) fetch(`/api/play/${p.id}/${stop ? 'stop' : 'progress'}`, { method: 'POST', keepalive: true, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }).catch(() => {});
    else api.quiet('POST', `/play/${p.id}/progress`, body).catch((e) => {
      if (/stopped by/.test(e.message)) { v.pause(); setError(e.message); }
    });
  };
  useEffect(() => {
    const t = setInterval(() => { if (video.current && !video.current.paused) tell(); }, 10000);
    const leave = () => tell(true, true);
    const hide = () => {
      if (!document.hidden) return;
      if (onTV) video.current?.pause(); // it would play on behind another app
      tell(false, true);
    };
    addEventListener('pagehide', leave);
    document.addEventListener('visibilitychange', hide);
    return () => { clearInterval(t); removeEventListener('pagehide', leave); document.removeEventListener('visibilitychange', hide); tell(true, true); now.current.gone = true; };
  }, []);

  // Looking for black bars in the video.
  useEffect(() => {
    if (!p || onTV) return; // a page can't see what LG's player shows
    const look = findBars();
    const t = setInterval(() => {
      const b = video.current && !video.current.paused && look(video.current);
      if (!b) return;
      clearInterval(t);
      setBars(b);
      api.quiet('POST', `/play/${p.id}/progress`, { position: video.current.currentTime, paused: video.current.paused, bars: b }).catch(() => {});
    }, 2000);
    return () => clearInterval(t);
  }, [p?.id]);

  useEffect(() => {
    const size = new ResizeObserver(([e]) => setBox({ width: e.contentRect.width, height: e.contentRect.height }));
    size.observe(screen.current);
    const onFull = () => setFull(!!document.fullscreenElement);
    document.addEventListener('fullscreenchange', onFull);
    document.body.classList.add('playing');
    onward = null;
    // Only right after a press, and an iPhone never lets a page do it.
    if (onPhone() && !document.fullscreenElement && document.fullscreenEnabled) fillScreen().catch(() => {});
    let lock;
    const awake = () => { if (!document.hidden) navigator.wakeLock?.request('screen').then((l) => { lock = l; }, () => {}); };
    awake();
    document.addEventListener('visibilitychange', awake);
    return () => {
      size.disconnect(); document.removeEventListener('fullscreenchange', onFull); document.removeEventListener('visibilitychange', awake);
      document.body.classList.remove('playing'); lock?.release();
      if (document.fullscreenElement && !now.current.next) document.exitFullscreen().catch(() => {});
    };
  }, []);

  // The controls go away while nothing happens.
  const hiding = useRef();
  const wake = (ms = onTV ? 5000 : 3000) => {
    setActive(true);
    setAway(false);
    clearTimeout(hiding.current);
    hiding.current = setTimeout(() => { if (video.current && !video.current.paused) setActive(false); }, ms);
  };
  useEffect(() => { wake(); return () => clearTimeout(hiding.current); }, [state.paused, panel]);

  const read = () => {
    const v = video.current;
    if (!v) return;
    if (v.readyState) now.current.last = { position: v.currentTime, paused: v.paused };
    let buffered = 0;
    for (let i = 0; i < v.buffered.length; i++) if (v.buffered.start(i) <= v.currentTime + 1) buffered = v.buffered.end(i);
    setState({ paused: v.paused, waiting: v.readyState < 3 && !v.ended, time: v.currentTime, buffered, volume: v.volume, muted: v.muted });
  };
  const toggle = () => { const v = video.current; if (v.paused) v.play().catch(() => {}); else v.pause(); };
  const seek = (t) => { video.current.currentTime = Math.min(Math.max(0, t), Math.max(0, p.duration - 1)); setEnded(false); read(); };
  const skip = (n) => seek(video.current.currentTime + n);
  // With a remote you hold an arrow to go far. The video follows once you let
  // go, as the player of a TV takes a moment for each jump.
  const [aim, setAim] = useState(null);
  const aiming = useRef({ to: null, n: 0, timer: 0 });
  const steer = (way, more) => {
    const a = aiming.current;
    a.n = more ? a.n + 1 : 0;
    a.to = Math.min(Math.max(0, (a.to ?? video.current.currentTime) + way * (a.n > 24 ? 60 : a.n > 8 ? 30 : 10)), Math.max(0, p.duration - 1));
    setAim(a.to);
    clearTimeout(a.timer);
    a.timer = setTimeout(() => { seek(a.to); a.to = null; setAim(null); }, 600);
  };
  useEffect(() => () => clearTimeout(aiming.current.timer), []);
  useEffect(() => (p ? showPlaying(p, { skip, seek, next: () => go(p.next) }) : undefined), [p?.id]);
  const fullscreen = () => {
    if (document.fullscreenElement) document.exitFullscreen();
    else fillScreen().catch(() => {});
  };
  const toggleFill = () => { setFill(!fill); remember('fill', fill ? '' : '1'); };

  // A swipe up or down changes how bright it is on the left and how loud on the
  // right. A page can't reach the light of the screen, so it darkens the video.
  const swiped = useRef(false), hidingLevel = useRef();
  const swipe = (e) => {
    swiped.current = false;
    if (e.pointerType !== 'touch' || !e.isPrimary || (panel && panel !== 'details') || e.target.closest('button, input, .player-panel, .player-error, .up-next')) return;
    const { pointerId, clientX: x, clientY: y } = e;
    const v = video.current;
    // From the edges the phone opens its own things.
    if (y < box.height * 0.1 || y > box.height * 0.9) return;
    const what = x < box.width / 2 ? 'brightness' : 'volume';
    let from = what === 'volume' ? (v.muted ? 0 : v.volume) : bright, start = y;
    const move = (m) => {
      if (m.pointerId !== pointerId) return;
      if (!swiped.current) {
        if (Math.abs(m.clientY - y) < 12 || Math.abs(m.clientY - y) < Math.abs(m.clientX - x)) return;
        swiped.current = true;
        start = m.clientY;
      }
      const to = Math.min(1, Math.max(0, from + (start - m.clientY) / (box.height * swipePart)));
      if (what === 'volume') {
        v.volume = to; v.muted = to === 0;
        if (Math.abs(v.volume - to) > 0.01) return; // an iPhone only listens to its own buttons
      } else setBright(to);
      clearTimeout(hidingLevel.current);
      setLevel({ what, to });
    };
    const up = (m) => {
      if (m.pointerId !== pointerId) return;
      removeEventListener('pointermove', move); removeEventListener('pointerup', up); removeEventListener('pointercancel', up);
      hidingLevel.current = setTimeout(() => setLevel(null), 700);
    };
    addEventListener('pointermove', move); addEventListener('pointerup', up); addEventListener('pointercancel', up);
  };

  // Moving the text follows your finger; it is saved when you let go.
  const saving = useRef();
  const restyle = (next, wait = 400) => {
    setStyle(next);
    clearTimeout(saving.current);
    saving.current = setTimeout(() => api.quiet('PUT', '/play/style', next).catch((e) => toast(e.message, true)), wait);
  };
  const move = (position, done) => { if (done) restyle(now.current.style, 0); else setStyle({ ...now.current.style, position }); };

  // The delay of the subtitle that is on. One is saved after the other, so the
  // last press counts.
  const track = p?.subtitles.find((t) => t.index === subtitle);
  const delay = track?.delay || 0;
  const setDelay = (next) => {
    const { id } = p;
    setP({ ...p, subtitles: p.subtitles.map((t) => (t === track ? { ...t, delay: next } : t)) });
    delaying.current = delaying.current.then(() => api.quiet('POST', `/play/${id}/delay`, { subtitle, delay: next })).catch((e) => toast(e.message, true));
  };

  const pickSubtitle = (index, list = p.subtitles) => {
    screen.current.querySelector('.player-panel')?.scrollTo(0, 0); // the list can be long, and its settings are at the top
    const to = list.find((t) => t.index === index), was = p.subtitles.find((t) => t.index === subtitle);
    remember('subtitles', to?.lang || '');
    if (to?.image || was?.image) { start({ subtitle: index }); return; }
    setSubtitle(index);
  };
  // A new subtitle, or one without its tags, shows without starting again.
  const changed = async (what) => {
    try {
      await delaying.current;
      const now = await api.quiet('POST', `/play/${p.id}/subtitles`, { ...what, subtitle });
      setP((old) => (old.id === p.id ? { ...old, subtitles: now.subtitles } : old));
      if (now.subtitle !== subtitle) pickSubtitle(now.subtitle, now.subtitles);
    } catch (e) { toast(e.message, true); }
  };
  const resumes = useRef(false); // once the dialog over the picture closes
  const tools = useSubtitleTools({
    p, track, changed,
    onOpen: () => { resumes.current = !video.current.paused; video.current.pause(); },
    onClose: () => { if (resumes.current) video.current.play().catch(() => {}); },
  });
  const lastSubtitle = useRef(-1);
  if (subtitle >= 0) lastSubtitle.current = subtitle;

  const forTV = () => ({ mediaId, season, episode, position: video.current.currentTime || p?.position, audio: p?.audio >= 0 ? p.audio : undefined, subtitle: p ? subtitle : undefined });

  const onEnded = () => { tell(); setActive(true); if (p.next) setEnded(true); else back(); };

  const key = (e) => {
    if (document.querySelector('dialog[open]')) return; // the keys are for what is over the player
    if (e.key === 'Tab') wake(8000);
    if (e.ctrlKey || e.metaKey || e.altKey || e.target.matches?.('input[type=text]')) return;
    const onButton = e.target.matches?.('button, a, input[type=checkbox]');
    const range = e.target.matches?.('input[type=range]');
    const does = {
      ' ': !onButton && toggle, k: toggle, ArrowLeft: !range && (() => skip(-10)), ArrowRight: !range && (() => skip(10)), j: () => skip(-10), l: () => skip(30),
      ArrowUp: !range && (() => { video.current.volume = Math.min(1, video.current.volume + 0.1); }), ArrowDown: !range && (() => { video.current.volume = Math.max(0, video.current.volume - 0.1); }),
      i: p && (() => setPanel(panel === 'details' ? '' : 'details')),
      m: () => { video.current.muted = !video.current.muted; }, f: fullscreen, n: p?.next && (() => go(p.next)),
      c: p && (() => { if (subtitle >= 0) pickSubtitle(-1); else { const t = p.subtitles.find((x) => x.index === lastSubtitle.current) || p.subtitles[0]; if (t) pickSubtitle(t.index); } }),
      '+': () => restyle({ ...style, size: Math.min(300, style.size + 10) }), '=': () => restyle({ ...style, size: Math.min(300, style.size + 10) }), '-': () => restyle({ ...style, size: Math.max(50, style.size - 10) }),
      PageUp: () => restyle({ ...style, position: Math.min(90, style.position + 2) }), PageDown: () => restyle({ ...style, position: Math.max(0, style.position - 2) }),
      z: toggleFill, s: skippable && (() => { if (skippable.last) go(p.next); else seek(skippable.end); }),
      g: canMove(track) && (() => setDelay(cleanDelay(delay - stepDelay))), h: canMove(track) && (() => setDelay(cleanDelay(delay + stepDelay))),
      Escape: () => { if (dismiss) dismiss(); else if (panel) setPanel(''); else if (!document.fullscreenElement) back(); },
    }[e.key];
    if (!does) return;
    e.preventDefault();
    wake();
    does();
  };
  // The remote of a TV. While the controls are away, left and right go through the
  // video and up and down bring them back; then the arrows go from button to
  // button (arrows.js). Back puts away the next episode or what can be skipped, then
  // the controls, and then leaves.
  const putAway = () => { clearTimeout(hiding.current); awayAt.current = Date.now(); setActive(false); setAway(true); };
  const remote = (e) => {
    if (document.querySelector('dialog[open]')) return;
    const on = document.activeElement, name = remoteKey(e), line = !!on?.closest?.('.timeline');
    const way = { ArrowLeft: -1, ArrowRight: 1, Rewind: -1, Forward: 1 }[name || e.key];
    const does = () => { e.preventDefault(); wake(); };
    if (name === 'Back') return;
    if (e.key === 'Escape') {
      if (dismiss) { e.preventDefault(); dismiss(); } else if (!panel && shown && p && !error && !ended) { e.preventDefault(); putAway(); } else key(e);
      return;
    }
    if (name && p && !error) {
      const v = video.current;
      if (way) steer(way, e.repeat); else if (name === 'PlayPause') toggle(); else if (name === 'Play') v.play().catch(() => {}); else if (name === 'Pause') v.pause(); else if (name === 'Stop') { e.preventDefault(); back(); return; }
      does();
      return;
    }
    if (panel && panel !== 'details') return;
    if (!p || error || ended) return;
    if (way && (line || (!shown && !on?.closest?.('.up-next')))) { steer(way, e.repeat); does(); return; }
    if (!shown && /^Arrow/.test(e.key)) { does(); return; }
    if (e.key === 'Enter' && (line || !on || on === document.body || on.closest('[inert]'))) { if (!e.repeat) toggle(); does(); return; }
    if (/^Arrow|^Enter$/.test(e.key)) wake();
  };
  const latest = useRef(key);
  latest.current = onTV ? remote : key;
  useEffect(() => { const on = (e) => latest.current(e); addEventListener('keydown', on, onTV); return () => removeEventListener('keydown', on, onTV); }, []);

  const cues = useCues(p, subtitle);
  const time = state.time - delay;
  let text = cues.filter((c) => time >= c.from && time < c.to).map((c) => c.text).join('\n');
  if (!text && panel === 'subtitles' && (canMove(track) || (!track && tab !== 'choose'))) text = strings.play.example;
  // Smooth enough for text, which timeupdate (four times a second) isn't.
  useEffect(() => {
    if (!cues.length || state.paused) return;
    const t = setInterval(() => { const time = video.current?.currentTime; if (time !== undefined) setState((s) => ({ ...s, time })); }, 100);
    return () => clearInterval(t);
  }, [cues, state.paused]);

  // The intro to skip, or the next episode as soon as the credits begin.
  const part = !error && !ended ? skipAt(p, state.time) : null;
  const skippable = !panel || panel === 'details' ? part : null;
  useEffect(() => { if (!part?.last && !ended) setDeclined(false); setPast(''); }, [part?.last, part?.start]);
  useEffect(() => {
    if (!part || state.paused || past) return;
    const t = setTimeout(() => setPast('time'), skipShows);
    return () => clearTimeout(t);
  }, [part?.start, state.paused, past]);

  const offered = !!skippable?.last && !declined; // the next episode, while the credits run
  const dismiss = offered ? () => setDeclined(true) : skippable && !skippable.last && !past ? () => setPast('back') : null;

  const covers = !onTV && fill && box.width > box.height;
  const shown = active || (state.paused && !away) || (!!panel && panel !== 'details'); // details can stay while you watch
  const pauses = state.paused ? strings.play.play : strings.play.pause;
  const press = (does) => (e) => { e.stopPropagation(); wake(); does(); };
  const frames = panel === 'details' && video.current?.getVideoPlaybackQuality?.();
  const names = { subtitles: 'Subtitles', options: 'Sound and quality', details: 'Playback details', tv: 'Play on a TV' };
  const tabbed = panel === 'subtitles' && p.subtitles.length > 0;
  const close = <button type="button" class="icon plain" aria-label="Close" onClick={() => setPanel('')}><Icon name="x" /></button>;
  const button = (name, icon, more) => (
    <button type="button" class="icon plain" aria-label={name} title={name} aria-expanded={more ? panel === more : undefined} onClick={() => { if (onTV) setTab('choose'); setPanel(panel === more ? '' : more); }}><Icon name={icon} size={24} /></button>
  );
  // Clicking the picture shows the controls on a touch screen, and pauses with a mouse.
  const tap = (e) => {
    if (swiped.current) { swiped.current = false; return; }
    if (panel && panel !== 'details') { setPanel(''); return; }
    if (e.pointerType === 'touch') { if (active && !state.paused) { clearTimeout(hiding.current); setActive(false); } else wake(); } else if (p) toggle();
  };

  return (
    <>
    {tools.dialog}
    <div class={`player ${shown ? '' : 'idle'}`} ref={screen} onPointerDown={swipe} onPointerMove={(e) => { if (e.pointerType !== 'touch' && Date.now() - awayAt.current > 1500) wake(); }} onClick={tap}>
      <video ref={video} class={covers ? 'fill' : ''} playsInline crossOrigin={onTV ? undefined : 'use-credentials'} onPlay={read} onPause={() => { read(); tell(); }} onTimeUpdate={read} onWaiting={read} onPlaying={read} onCanPlay={read} onProgress={read} onVolumeChange={read} onEnded={onEnded} />
      {!error && <Subtitle text={text} style={style} bars={screenBars(box, video.current, bars, covers, p)} box={box} onMove={move}
        lift={shown && panel !== 'subtitles' ? Math.min(40, ((onTV ? 240 : 108) / box.height) * 100) : 0} />}
      {bright < 1 && <div class="player-dark" style={{ opacity: (1 - bright) * 0.9 }} />}
      {level && (
        <div class="player-level" role="status" aria-label={`${strings.play[level.what]} ${Math.round(level.to * 100)}%`}>
          <Icon name={level.what === 'brightness' ? 'sun' : level.to ? 'volume' : 'mute'} size={22} />
          <i><b style={{ width: `${level.to * 100}%` }} /></i><span>{Math.round(level.to * 100)}%</span>
        </div>
      )}
      {state.waiting && !error && <div class="player-wait"><Spinner /></div>}
      {error && (
        <div class="player-error" role="alert" onClick={(e) => e.stopPropagation()}>
          <Icon name="warn" size={32} /><p>{error}</p>
          <div class="actions"><button type="button" class="solid" onClick={() => { retried.current = 0; start(); }}>Try again</button><button type="button" onClick={back}>Back</button></div>
        </div>
      )}
      <div class="player-top" onClick={(e) => e.stopPropagation()} inert={!shown}>
        <button type="button" class="icon plain" aria-label="Back" title="Back" onClick={back}><Icon name="left" size={26} /></button>
        <div class="grow"><strong>{p?.title}</strong>{p?.line && <span class="small">{p.line}</span>}</div>
        {p && button('Playback details', 'info', 'details')}
        {can('cast') && (devices.length > 0 || chrome()) && button('Play on a TV', 'cast', 'tv')}
      </div>
      {p && !error && !ended && (!panel || panel === 'details') && (
        <div class="player-middle" inert={!shown}>
          <button type="button" class="icon" aria-label={strings.play.back10} onClick={press(() => skip(-10))}><Icon name="back10" size={28} /></button>
          <button type="button" class={`icon big ${state.waiting ? 'waiting' : ''}`} aria-label={pauses} onClick={press(toggle)}><Icon name={state.paused ? 'play' : 'pause'} size={40} /></button>
          <button type="button" class="icon" aria-label={strings.play.on30} onClick={press(() => skip(30))}><Icon name="on30" size={28} /></button>
        </div>
      )}
      {p && !error && (
        // Out of the way while you place the subtitles.
        <div class={`player-foot ${panel === 'subtitles' ? 'away' : ''}`} onClick={(e) => e.stopPropagation()} inert={!shown || panel === 'subtitles'}>
          <Slider value={aim ?? state.time} max={p.duration} buffered={state.buffered} onChange={seek} onHold={(on) => wake(on ? 60000 : 3000)} />
          <div class="player-buttons">
            {/* A touch screen has these in the middle of the picture. */}
            <button type="button" class="icon plain with-mouse" aria-label={strings.play.back10} title={strings.play.back10} onClick={() => skip(-10)}><Icon name="back10" size={26} /></button>
            <button type="button" class="icon plain big with-mouse" aria-label={pauses} title={pauses} onClick={toggle}><Icon name={state.paused ? 'play' : 'pause'} size={32} /></button>
            <button type="button" class="icon plain with-mouse" aria-label={strings.play.on30} title={strings.play.on30} onClick={() => skip(30)}><Icon name="on30" size={26} /></button>
            {p.next && <button type="button" class="icon plain" aria-label={`Next: ${p.next.title}`} title={`Next: ${p.next.title}`} onClick={() => go(p.next)}><Icon name="skip" size={24} /></button>}
            <span class="grow" />
            {!onTV && <span class="player-volume">
              <button type="button" class="icon plain" aria-label={state.muted ? 'Sound on' : 'Sound off'} title={state.muted ? 'Sound on' : 'Sound off'} onClick={() => { video.current.muted = !video.current.muted; }}><Icon name={state.muted || !state.volume ? 'mute' : 'volume'} size={24} /></button>
              <input type="range" min={0} max={1} step={0.05} aria-label="Volume" value={state.muted ? 0 : state.volume} style={{ '--at': `${(state.muted ? 0 : state.volume) * 100}%` }}
                onInput={(e) => { video.current.muted = false; video.current.volume = Number(e.currentTarget.value); }} />
            </span>}
            {/* Out of step is what you notice while you watch, so a remote gets there at once. */}
            {onTV && canMove(track) && <button type="button" class="icon plain" aria-label={strings.tv.subtitleDelay} onClick={() => { setTab('adjust'); setPanel('subtitles'); }}><Icon name="clock" size={24} /></button>}
            {button('Subtitles', 'subtitle', 'subtitles')}
            {button('Sound and quality', 'tune', 'options')}
            {!onTV && <button type="button" class="icon plain player-fill" aria-label={fill ? strings.play.whole : strings.play.fill} title={fill ? strings.play.whole : strings.play.fill} onClick={toggleFill}><Icon name={fill ? 'fit' : 'fill'} size={24} /></button>}
            {!onTV && document.fullscreenEnabled && <button type="button" class="icon plain" aria-label={full ? strings.play.leaveFull : strings.play.full} title={full ? strings.play.leaveFull : strings.play.full} onClick={fullscreen}><Icon name={full ? 'small' : 'full'} size={24} /></button>}
          </div>
        </div>
      )}
      {panel && (
        <div class={`player-panel ${panel === 'details' ? 'watching' : ''}`} role="dialog" aria-label={names[panel]} onClick={(e) => e.stopPropagation()}>
          {!tabbed && <div class="player-panel-head"><h2>{names[panel]}</h2>{close}</div>}
          {panel === 'subtitles' && (
            <Subtitles p={p} value={subtitle} tab={tab} onTab={setTab} onPick={(index) => pickSubtitle(index)} tools={tools.buttons} close={tabbed && close} style={style} delay={delay} onChange={restyle} onDelay={setDelay} />
          )}
          {panel === 'options' && (
            <>
              {p.audioTracks.length > 1 && <><h3>Sound</h3><Choice label="Sound" options={p.audioTracks.map((t) => [t.index, trackName(t)])} value={p.audio}
                onPick={(audio) => { remember('sound', p.audioTracks.find((t) => t.index === audio)?.lang || ''); start({ audio }); setPanel(''); }} /></>}
              <h3>Quality</h3>
              <Choice label="Quality" options={p.qualities.map((q) => [q, qualityNames[q]])} value={p.quality} onPick={(quality) => { remember('quality', quality); start({ quality }); setPanel(''); }} />
            </>
          )}
          {panel === 'details' && <Details p={p} more={[
            ['Shown as', video.current?.videoWidth > 0 && `${video.current.videoWidth}x${video.current.videoHeight}`],
            ['Ready', `${Math.max(0, Math.round(state.buffered - state.time))} seconds ahead`],
            ['Frames', frames && frames.totalVideoFrames > 0 && `${frames.droppedVideoFrames} of ${frames.totalVideoFrames} skipped`],
          ]} />}
          {panel === 'tv' && <TVChoice request={forTV} onPick={() => { setPanel(''); video.current.pause(); }} onPlaying={back} />}
        </div>
      )}
      {p?.next && (ended || offered)
        ? <UpNext next={p.next} counts={ended || !state.paused} stay={ended ? strings.play.stop : strings.play.notNow} onGo={() => go(p.next)} onStay={ended ? back : () => setDeclined(true)} />
        : skippable && !skippable.last && (!past || (past === 'time' && shown)) && <button type="button" class="player-skip" onClick={press(() => seek(skippable.end))}><Icon name="skip" size={16} />{skipLabel(skippable)}</button>}
    </div>
    </>
  );
}

// UpNext starts the next episode by itself after a few seconds. It waits while
// the video is paused.
function UpNext({ next, counts, stay, onGo, onStay }) {
  const [left, setLeft] = useState(10);
  useEffect(() => {
    if (!counts) return;
    const t = setTimeout(() => { if (left <= 1) onGo(); else setLeft(left - 1); }, 1000);
    return () => clearTimeout(t);
  }, [left, counts]);
  return (
    <div class="up-next" onClick={(e) => e.stopPropagation()}>
      <span class="small">{fillIn(strings.play.nextIn, { n: left })}</span>
      <strong>{next.title}</strong>
      <div class="actions"><button type="button" class="solid" onClick={onGo}>{strings.play.playNow}</button><button type="button" onClick={onStay}>{stay}</button></div>
    </div>
  );
}
