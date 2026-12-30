// The app on an LG TV as a TV to play on: somebody presses Play on a phone, and the
// video starts here with LG's own player. The app waits for that while it is open, and
// seer opens it when it isn't (internal/play/lg.go). From then on seer gives orders, as
// it does to a browser that casts, and this page says how the video is doing.
//
// What somebody starts on the TV itself goes the same way (WatchOnTV), so a phone can
// connect with the TV and steer that too.
//
// The network can be away for a moment, or seer restarts. The video plays on from what
// the TV has, and this page asks again until seer is there.
import { useEffect, useRef, useState } from 'preact/hooks';
import { Devices } from './devices.jsx';
import { attach, Player } from './player.jsx';
import { choices, remember } from './playing.js';
import { follow } from './stuck.js';
import { toast } from './dialog.jsx';
import { anotherTorrent, drop, StreamStarts, untilReady, useTorrent } from './streams.jsx';
import { useSubtitleTools } from './subtitle-tools.jsx';
import { begin, connect, hear, onKey, Screen } from './tv-player.jsx';
import { addresses, model, tvPlayer } from './webos.js';
import './tv-player.css';

const sleep = (ms) => new Promise((r) => { setTimeout(r, ms); });

// call is not api.js's, as none of this changes a page.
async function call(path, body, more) {
  // Without an end to it, a call from just before the network went can take minutes.
  const res = await fetch(`/api/tv/${path}`, body && { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal: AbortSignal.timeout(10000), ...more });
  if (!res.ok) throw Object.assign(new Error(res.statusText), { status: res.status });
  return res.status === 204 ? null : res.json();
}

// ---------------------------------------------------------------- waiting

// myID is how seer knows this TV when it gets another address.
let made = '';
function myID() {
  try { made ||= localStorage.getItem('seer.tv') || ''; } catch { /* without it a new one each time */ }
  if (!made) {
    made = [...crypto.getRandomValues(new Uint8Array(16))].map((b) => b.toString(16).padStart(2, '0')).join('');
    try { localStorage.setItem('seer.tv', made); } catch { /* the same */ }
  }
  return made;
}

// thisTV is what the app says of itself.
async function thisTV() {
  const [device, less] = await Promise.all([tvPlayer(false), tvPlayer(true)]);
  return { id: myID(), addresses: await addresses(), model: await model(), device, less };
}

// shown waits until the app is in front: behind another one it can't play.
const shown = () => (document.hidden ? new Promise((r) => { document.addEventListener('visibilitychange', r, { once: true }); }).then(shown) : null);

// useWaitForPhone waits for something to play while on is true, on any page.
export function useWaitForPhone(on) {
  useEffect(() => {
    if (!on) return undefined;
    let over = false, asking;
    const stop = () => asking?.abort();
    const hide = () => { if (document.hidden) stop(); };
    document.addEventListener('visibilitychange', hide);
    (async () => {
      while (!over) {
        await shown();
        if (over) return;
        asking = new AbortController();
        // A TV that went to standby may never hear the end of a call.
        const late = setTimeout(stop, 40000);
        try {
          const { key } = await call('app', await thisTV(), { signal: asking.signal });
          if (key && !over) {
            const to = `#/from-phone/${key}`;
            // The player that is open makes room, as a TV plays one video at a time.
            if (/^#\/watch\//.test(location.hash)) location.replace(to); else location.hash = to;
            return;
          }
        } catch (e) {
          // Playing on TVs is off, or this isn't a TV that seer can know.
          if (!over && e.name !== 'AbortError') await sleep(e.status ? 60000 : 3000);
        } finally { clearTimeout(late); }
      }
    })();
    return () => { over = true; stop(); document.removeEventListener('visibilitychange', hide); };
  }, [on]);
}

// ---------------------------------------------------------------- playing

const home = () => { if (/^#\/from-phone\//.test(location.hash)) location.replace('#/'); };

// FromPhone plays what seer says. own is for what somebody started on this TV:
// leave() goes back, failed(why) comes when seer can't play it, and lost(where) when
// seer forgot about this TV while they were out of touch.
export function FromPhone({ id, own }) {
  const element = useRef();
  useEffect(() => (id ? play(element.current, id, own) : undefined), [id]);
  return <div class="from-phone"><video ref={element} playsInline /><Screen /></div>;
}

// WatchOnTV is the player for what somebody chooses on the TV. When seer can't steer
// this TV, because playing on TVs is off or it doesn't know its address, the player of
// the web app does it alone.
export function WatchOnTV({ mediaId, season, episode, stream, at }) {
  const [now, setNow] = useState({ stream, mediaId, season, episode, at }); // and key, or alone
  const [status, setStatus] = useState(null); // of the stream, until it plays
  const gone = useRef(false), begun = useRef(false);
  useWaitForPhone(!!now.alone);
  const start = async (what) => {
    setNow(what);
    if (what.stream) {
      try { if (!await untilReady(what.stream, setStatus, () => !gone.current)) return; } catch {
        if (!gone.current) setNow({ ...what, alone: true }); // the player says why
        return;
      }
    }
    for (let i = 0; ; i++) {
      try {
        const { at: position, ...wish } = what;
        const { key } = await call('play', { app: await thisTV(), ...choices(), ...wish, position });
        if (gone.current) call(`links/${key}`, { gone: true }).catch(() => {});
        else { begun.current = true; setNow({ ...what, key }); }
        return;
      } catch (e) {
        if (gone.current) return;
        if (e.status || i === 3) { setNow({ ...what, alone: true }); return; }
        await sleep(1000 * (i + 1)); // the network is away for a moment
      }
    }
  };
  useEffect(() => {
    start(now);
    // Loading the page again goes on from where you are, not from here.
    if (at !== undefined) history.replaceState(history.state, '', location.hash.split('?')[0]);
    return () => { gone.current = true; if (stream && !begun.current) drop(stream); };
  }, []);
  const leave = () => { if (gone.current) return; gone.current = true; if (history.length > 1) history.back(); else location.hash = '#/'; };
  const starts = !!stream && !now.key && !now.alone;
  // The screen of the player has keys of its own, and isn't there yet.
  useEffect(() => {
    if (!starts) return undefined;
    const key = (e) => { if (e.key === 'Escape') { e.preventDefault(); leave(); } };
    addEventListener('keydown', key);
    return () => removeEventListener('keydown', key);
  }, [starts]);
  if (starts) {
    return <div class="player"><div class="player-starts"><StreamStarts status={status} onOther={() => anotherTorrent(status?.title, Math.floor(now.at || 0), true)} /></div></div>;
  }
  if (now.alone) return <Player stream={now.stream} mediaId={now.mediaId} season={now.season} episode={now.episode} at={now.at} failed={now.error} />;
  return (
    <FromPhone id={now.key} own={{
      leave,
      failed: (what) => setNow({ ...what, alone: true }),
      lost: start,
    }} />
  );
}

// play does what seer says until it is over, and returns how to end it.
function play(video, id, own) {
  let over = false;
  let what = null; // what seer said of the video that plays
  let seen = 0; // where it last was: a player that failed may not know
  let dropped = false; // seer was out of reach
  let content = ''; // the address of what plays, as seer knows it
  let ready = false; // it has begun
  let place = 0; // where it begins, until it has
  let broken = ''; // why it ended by itself
  let detach = () => {};
  let reload = () => {}; // loads it again from where it is
  let lookAgain = () => {}; // looks whether the video goes on, once seer is back
  let instead = () => {}; // ends the wait for a video that another one takes the place of

  const status = () => {
    const ended = broken || (video.ended && 'FINISHED') || '';
    const player = !content || ended ? 'IDLE' : !ready ? 'LOADING' : video.paused ? 'PAUSED' : video.readyState < 3 ? 'BUFFERING' : 'PLAYING';
    return { player, ended, position: (ready ? video.currentTime : place) || 0, content, hidden: document.hidden };
  };

  // One after the other, or an old state could come last. A state that waits for its
  // turn is as good as a newer one.
  let telling = Promise.resolve(), waits = false;
  const tell = (more) => {
    if (!more && waits) return telling;
    if (!more) waits = true;
    telling = telling.then(async () => {
      if (!more) waits = false;
      for (let i = 0; i < 10 && !over; i++) {
        try { await call(`links/${id}`, { status: status(), ...more }); return; } catch (e) {
          if (e.status === 404) { forgotten(); return; }
          if (!e.status) dropped = true;
          await sleep(Math.min(1000 * (i + 1), 5000));
        }
      }
    });
    return telling;
  };
  const changed = () => { if (content) tell(); };

  // end tells seer where it was. It also goes when the page does.
  const end = () => {
    if (over) return;
    fetch(`/api/tv/links/${id}`, { method: 'POST', keepalive: true, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ status: status(), gone: true }) }).catch(() => {});
    over = true;
  };
  const back = own ? own.leave : home;
  function leave() { if (over) return; over = true; back(); }
  // forgotten is when seer no longer knows of this video. Somebody stopped it, unless
  // the two were out of touch: then it goes on from here.
  function forgotten() {
    if (over) return;
    if (!own || !dropped || !what) { leave(); return; }
    over = true;
    own.lost({
      stream: what.stream, mediaId: what.mediaId, season: what.season, episode: what.episode, at: ready ? video.currentTime : place, paused: video.paused,
      audio: what.audio >= 0 ? what.audio : undefined, subtitle: what.subtitle, quality: what.quality,
    });
  }

  // reachable waits until seer answers. It tells whether that was at once.
  const reachable = async () => {
    for (let first = true; !over; first = false) {
      try { if ((await fetch('/api/health', { cache: 'no-store', signal: AbortSignal.timeout(5000) })).ok) return first; } catch { /* not yet */ }
      await sleep(2000);
    }
    return false;
  };

  const say = (type, more) => {
    if (type === 'DO' && more.action === 'stop') { if (!over) { end(); back(); } return; } // Back works also without seer
    if (own && what && type === 'DO' && more.action === 'tracks') { // for the next title too
      const lang = (list, index) => list?.find((t) => t.index === index)?.lang || '';
      if (more.audio !== undefined) remember('sound', lang(what.audioTracks, more.audio));
      if (more.subtitle !== undefined) remember('subtitles', lang(what.subtitles, more.subtitle));
      if (more.quality) remember('quality', more.quality);
    }
    tell({ said: { type, ...more } });
  };
  const TheDevices = ({ onPick }) => <Devices from={{ link: id, content }} onPick={onPick} />;
  connect({ video, say, useTools: useSubtitleTools, useTorrent, Devices: TheDevices, players: {
    play: () => video.play().catch(() => {}), pause: () => video.pause(), seek: (t) => { video.currentTime = t; },
  } });

  // Before the keys below, which stop everything after them.
  const watch = follow(video, { tell: (what) => say('HAPPENED', { what }), again: () => reload() });

  const load = async ({ media, currentTime, autoplay }) => {
    detach(); instead();
    ready = false; broken = ''; place = currentTime || 0;
    content = media.contentId;
    seen = place;
    what = media.customData;
    // Loading the page again plays this one.
    if (own && !what.stream && /^#\/watch\//.test(location.hash)) history.replaceState(history.state, '', `#/watch/${what.mediaId}/${what.season}/${what.episode}`);
    begin(media, location.origin);
    const mine = content;
    let gone = () => {}, was = false; // whether it played before
    let mending = false, mended = 0;
    await new Promise((resolve, reject) => {
      instead = () => reject(new Error('something else plays'));
      const failed = async (why) => {
        if (over || content !== mine || mending) return;
        mending = true;
        const plays = was ? !video.paused : autoplay;
        if (ready) place = seen;
        ready = false;
        changed();
        const there = await reachable();
        mending = false;
        if (over || content !== mine) return;
        // The network was away, or seer restarted: the video itself is fine. The page
        // may only see the end of that, so what played gets one more chance anyway.
        if (!there || (was && Date.now() - mended > 60000)) { mended = Date.now(); detach(); put(plays); return; }
        if (!was) { reject(new Error(why)); return; }
        broken = 'ERROR'; // it began, and then came something the TV can't play
        changed();
      };
      lookAgain = () => {
        if (content !== mine || !ready || video.paused || video.ended || document.hidden) return;
        const from = video.currentTime;
        setTimeout(() => { if (content === mine && ready && !video.paused && !video.ended && video.readyState < 3 && video.currentTime === from) failed('It stands still.'); }, 8000);
      };
      const begun = () => { ready = true; was = true; resolve(); };
      const put = (starts) => {
        video.addEventListener('loadeddata', begun, { once: true });
        gone = () => video.removeEventListener('loadeddata', begun);
        const p = { url: mine, position: place, direct: !/\.m3u8$/.test(mine) };
        attach(video, p, failed, !media.customData?.byPage).then((d) => {
          detach = () => { detach = () => {}; gone(); d(); };
          if (over || content !== mine) { d(); return; }
          if (starts && !document.hidden) video.play().catch(() => {});
        }, () => failed('The player did not load.'));
      };
      reload = () => {
        if (over || broken || content !== mine || !ready) return;
        place = video.currentTime;
        ready = false;
        detach();
        put(true);
      };
      put(autoplay);
    });
  };

  const run = async ({ id: done, message }) => {
    let error = '', failing = null;
    try {
      switch (message.type) {
        case 'LOAD': await load(message); break;
        case 'PLAY': watch.by('the phone'); video.play().catch(() => {}); break;
        case 'PAUSE': watch.by('the phone'); video.pause(); break;
        case 'SEEK': video.currentTime = message.currentTime; break;
        case 'SEER':
          if (message.message.type === 'FAILED' && own) { failing = message.message; break; }
          if (message.message.type === 'REFUSED') { toast(message.message.error, true); break; }
          if (message.message.type === 'SHOW') what = { ...what, ...message.message };
          hear(message.message);
          break;
        case 'STOP': break;
        default: throw new Error('this page is too old for that');
      }
    } catch (e) { error = e.message || 'failed'; }
    await tell({ done, error });
    if (message.type === 'STOP') leave();
    if (failing && !over) {
      const { mediaId, season, episode } = failing;
      const same = what && what.mediaId === mediaId && what.season === season && what.episode === episode;
      end();
      own.failed({ mediaId, season, episode, at: same ? seen || place : undefined, error: failing.error });
    }
  };

  (async () => {
    for (let after = 0; !over;) {
      const asking = new AbortController(), late = setTimeout(() => asking.abort(), 40000);
      try {
        if (document.hidden) { await shown(); dropped = true; } // that may have been the whole night
        const res = await fetch(`/api/tv/links/${id}?after=${after}`, { signal: asking.signal });
        if (res.status === 404) { forgotten(); return; }
        if (res.status === 401 || res.status === 403) { leave(); return; }
        if (!res.ok) throw new Error(res.statusText);
        const { orders } = await res.json();
        if (dropped) { dropped = false; changed(); lookAgain(); }
        orders.forEach((o) => { after = o.id; run(o); });
      } catch { dropped = true; if (!over) await sleep(2000); } finally { clearTimeout(late); }
    }
  })();

  const events = ['play', 'pause', 'playing', 'waiting', 'seeked', 'ended'];
  events.forEach((e) => video.addEventListener(e, changed));
  const time = () => { if (ready && !video.error) seen = video.currentTime; };
  video.addEventListener('timeupdate', time);
  const beat = setInterval(changed, 5000);
  // It would play on behind another app.
  const hide = () => { if (document.hidden) video.pause(); changed(); };
  document.addEventListener('visibilitychange', hide);
  addEventListener('pagehide', end);
  // Before arrows.js, whose Back would leave the page.
  const key = (e) => { if (document.querySelector('dialog[open]')) return; e.preventDefault(); e.stopImmediatePropagation(); if (e.type === 'keydown') onKey(e); };
  const kinds = ['keydown', 'keyup'];
  kinds.forEach((k) => addEventListener(k, key, true));
  document.body.classList.add('playing');
  return () => {
    end();
    watch.stop();
    detach();
    events.forEach((e) => video.removeEventListener(e, changed));
    video.removeEventListener('timeupdate', time);
    clearInterval(beat);
    document.removeEventListener('visibilitychange', hide);
    removeEventListener('pagehide', end);
    kinds.forEach((k) => removeEventListener(k, key, true));
    document.body.classList.remove('playing');
  };
}
