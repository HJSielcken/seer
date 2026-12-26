// seer's own player on the TV. Google's library talks to who casts and plays the
// video; this page draws what is over it: the subtitles, a button to skip the
// intro, and the next episode while the credits run. seer sends what it needs
// for that along with the video, and says it again when something changes
// (internal/play/own.go).
import { render } from 'preact';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { clock as timeOfDay } from '../src/format.js';
import { clock, parseVTT, placeSubtitle, screenBars, skipAt, skipLabel, skipShows, styled } from '../src/screen.jsx';
import { fill, strings } from '../src/strings.js';
import { Icon } from '../src/icons.jsx';
import { lookOf } from '../src/subtitle-look.js';
import '../src/fonts.css';
import './tv.css';

const space = 'urn:x-cast:nl.sielcken.seer';
const countFrom = 10;
const words = strings.play;
const video = document.getElementById('video');

let show = () => {}; // set by the page below
let players;
let loaded = false; // whether there is a picture of the video that was asked for last
video.addEventListener('loadeddata', () => { loaded = true; });

const say = (type, content) => window.cast.framework.CastReceiverContext.getInstance().sendCustomMessage(space, undefined, { type, content });

// reachable gives the address of the video that works from here. A page with
// https may not be allowed to open the plain address of seer in the same
// network. Then the video comes from where this page came from.
async function reachable(address) {
  const there = new URL(address);
  if (there.origin === location.origin) return there.origin;
  const stop = new AbortController();
  const late = setTimeout(() => stop.abort(), 2500);
  try {
    await fetch(`${there.origin}/play/tv/`, { mode: 'no-cors', signal: stop.signal });
    return there.origin;
  } catch { return location.origin; } finally { clearTimeout(late); }
}

const at = (origin, address) => { const u = new URL(address); return origin + u.pathname + u.search; };

function start() {
  const { framework } = window.cast;
  const context = framework.CastReceiverContext.getInstance();
  const { MessageType } = framework.messages;
  players = context.getPlayerManager();
  players.setMediaElement(video);
  players.setMessageInterceptor(MessageType.LOAD, async (request) => {
    const { media } = request;
    const origin = await reachable(media.contentId);
    // contentId stays as seer gave it, as that is how seer knows it is its own.
    media.contentUrl = at(origin, media.contentId);
    const own = media.customData || {};
    const track = (own.subtitles || []).find((t) => t.index === own.subtitle);
    loaded = false;
    show({
      ...own, content: media.contentId, origin, title: media.metadata?.title || '', line: media.metadata?.subtitle || '',
      duration: media.duration || 0, delay: track?.delay || 0, stayed: false,
    });
    return request;
  });
  context.addCustomMessageListener(space, ({ data }) => {
    if (data.type === 'SHOW') show((p) => p && { ...p, subtitles: data.subtitles || p.subtitles, subtitle: data.subtitle, delay: data.delay || 0, style: data.style });
    if (data.type === 'STAY') show((p) => p && { ...p, stayed: true });
  });
  const options = new framework.CastReceiverOptions();
  options.customNamespaces = { [space]: framework.system.MessageType.JSON };
  // An LG TV asked for three pieces of six seconds before it started, which for a film
  // in 4K is 70 MB. Two are enough to go on without a stop. A TV on which Google
  // plays HLS another way counts in seconds instead, 10 by itself.
  options.playbackConfig = new framework.PlaybackConfig();
  options.playbackConfig.autoResumeNumberOfSegments = 2;
  options.playbackConfig.autoResumeDuration = 5;
  context.start(options);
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
  const url = p.subtitles?.find((t) => t.index === p.subtitle && !t.image)?.url;
  const from = url && at(p.origin, url);
  useEffect(() => {
    setCues([]);
    if (!from) return;
    let gone = false;
    fetch(from).then((r) => (r.ok ? r.text() : '')).then((text) => { if (!gone) setCues(parseVTT(text)); }, () => {});
    return () => { gone = true; };
  }, [from]);
  return cues;
}

function Subtitle({ p, lift }) {
  const ref = useRef();
  const cues = useCues(p);
  const [height, setHeight] = useState(0);
  const text = useVideo((v) => {
    const now = v.currentTime - p.delay;
    return cues.filter((c) => now >= c.from && now < c.to).map((c) => c.text).join('\n');
  }, [cues, p.delay]);
  const box = { width: innerWidth, height: innerHeight };
  const size = Math.max(11, box.height * 0.048 * (p.style.size / 100));
  useLayoutEffect(() => { setHeight(ref.current ? (ref.current.offsetHeight / box.height) * 100 : 0); }, [text, size, p.style.font, p.style.background]);
  if (!text) return null;
  const bottom = Math.max(placeSubtitle(p.style, height, screenBars(box, video, p.bars)), lift);
  const look = lookOf(p.style, size);
  return <div class="sub-text" ref={ref} style={{ ...look.text, bottom: `${bottom}%` }}><span style={look.box}>{styled(text)}</span></div>;
}

// UpNext counts down to the next episode, which seer starts. It waits while the
// video is paused.
function UpNext({ p, paused }) {
  const [left, setLeft] = useState(countFrom);
  const [asked, setAsked] = useState(0);
  const go = () => { setLeft(0); setAsked(asked + 1); say('NEXT', p.content); };
  useEffect(() => {
    if (paused && left) return;
    // Asking again is for when seer was away for a moment.
    const t = setTimeout(() => { if (left > 1) setLeft(left - 1); else go(); }, left ? 1000 : 5000);
    return () => clearTimeout(t);
  }, [paused, left, asked]);
  return (
    <div class="next">
      <span>{left ? fill(words.nextIn, { n: left }) : words.startingNow}</span>
      <strong>{p.next.title}</strong>
      <div>
        <button type="button" onClick={go}>{words.playNow}</button>
        <button type="button" onClick={() => { say('STAYED', p.content); show({ ...p, stayed: true }); }}>{words.notNow}</button>
      </div>
    </div>
  );
}

// useKeys has the arrows and OK of the TV's own remote choose a button. While
// there is none they do what they always do.
function useKeys(shown) {
  useEffect(() => {
    if (!shown) return;
    const buttons = () => [...document.querySelectorAll('button')];
    buttons()[0]?.focus();
    const on = (e) => {
      const list = buttons(), i = list.indexOf(document.activeElement);
      if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') list[Math.min(list.length - 1, Math.max(0, i + (e.key === 'ArrowLeft' ? -1 : 1)))]?.focus();
      else if (e.key === 'Enter') (list[i] || list[0])?.click();
      else return;
      e.preventDefault();
    };
    addEventListener('keydown', on);
    return () => removeEventListener('keydown', on);
  }, [shown]);
}

// Loading is there until the first picture of the video, which can take a while.
function Loading({ p }) {
  const [failed, setFailed] = useState('');
  return (
    <div class="loading">
      {p.backdrop && failed !== p.backdrop && <img src={p.backdrop} alt="" onError={() => setFailed(p.backdrop)} />}
      <div class="shade" />
      <img class="mark" src={logo} alt="" />
      <div class="about">
        <strong>{p.title}</strong>{p.line && <span>{p.line}</span>}
        <i><b /></i><span>{words.startingNow}</span>
      </div>
    </div>
  );
}

const Watching = ({ p }) => (useVideo(() => loaded, [p.content]) ? <Playing p={p} /> : <Loading p={p} />);

function Playing({ p }) {
  const paused = useVideo((v) => v.paused, []);
  const waiting = useVideo((v) => v.readyState < 3 && !v.ended, []);
  const now = useVideo((v) => Math.floor(v.currentTime), []);
  const ended = useVideo((v) => v.ended, []);
  const ends = useVideo((v) => (p.duration ? timeOfDay(new Date(Date.now() + Math.max(0, p.duration - v.currentTime) * 1000)) : ''), [p.duration]);
  // Shown while paused, and for a moment at the start and after a jump.
  const [recent, setRecent] = useState(true);
  useEffect(() => {
    let t;
    const wake = () => { setRecent(true); clearTimeout(t); t = setTimeout(() => setRecent(false), 4000); };
    wake();
    ['seeked', 'play', 'pause'].forEach((e) => video.addEventListener(e, wake));
    return () => { clearTimeout(t); ['seeked', 'play', 'pause'].forEach((e) => video.removeEventListener(e, wake)); };
  }, [p.content]);
  const skip = ended ? null : skipAt(p, now);
  const next = skip?.last && !p.stayed;
  const info = recent || paused;
  const far = `${p.duration ? Math.min(100, (now / p.duration) * 100) : 0}%`;
  // The button to skip something goes after a moment, and then shows along with the rest.
  const [past, setPast] = useState(false);
  useEffect(() => { setPast(false); }, [skip?.start]);
  useEffect(() => {
    if (!skip || paused || past) return;
    const t = setTimeout(() => setPast(true), skipShows);
    return () => clearTimeout(t);
  }, [skip?.start, paused, past]);
  const skips = skip && !skip.last && (!past || info);
  useKeys(next ? 'next' : skips ? skip.type : '');
  return (
    <>
      {p.style && <Subtitle p={p} lift={info ? 30 : 0} />}
      {waiting && <div class="wait" />}
      <div class={`pausing ${paused ? '' : 'away'}`}><img class="mark" src={logo} alt="" /></div>
      <div class={`info ${info ? '' : 'away'}`}>
        <strong>{p.title}</strong>
        <div class="under"><span>{p.line}</span>{ends && <span>{fill(words.endsAt, { time: ends })}</span>}</div>
        <div class="line">
          {paused && !waiting && <Icon name="pause" size={28} />}
          <span>{clock(now)}</span><i><b style={{ width: far }} /><u style={{ left: far }} /></i><span>{clock(p.duration)}</span>
        </div>
      </div>
      <div class={`corner ${info ? 'up' : ''}`}>
        {next && <UpNext key={p.content} p={p} paused={paused} />}
        {skips && <button type="button" onClick={() => players.seek(skip.end)}><Icon name="skip" size={24} />{skipLabel(skip)}</button>}
      </div>
    </>
  );
}

function TV() {
  const [p, setP] = useState(null);
  show = setP;
  if (p) return <Watching p={p} />;
  return <div class="idle"><img src={logo} alt="" /><strong>seer</strong></div>;
}

const logo = `data:image/svg+xml,${encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="4 8 24 16"><path d="M4 16s4.5-8 12-8 12 8 12 8-4.5 8-12 8S4 16 4 16z" fill="#ffe24a"/><circle cx="16" cy="16" r="4.5" fill="#000"/></svg>')}`;

render(<TV />, document.getElementById('app'));
if (window.cast?.framework) start();
