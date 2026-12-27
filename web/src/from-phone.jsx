// The app on an LG TV as a TV to play on: somebody presses Play on a phone, and the
// video starts here with LG's own player. The app waits for that while it is open, and
// seer opens it when it isn't (internal/play/lg.go). From then on seer gives orders, as
// it does to a browser that casts, and this page says how the video is doing.
import { useEffect, useRef } from 'preact/hooks';
import { attach } from './player.jsx';
import { follow } from './stuck.js';
import { begin, connect, hear, onKey, Screen } from './tv-player.jsx';
import { addresses, model, tvPlayer } from './webos.js';
import './tv-player.css';

const sleep = (ms) => new Promise((r) => { setTimeout(r, ms); });

// call is not api.js's, as none of this changes a page.
async function call(path, body, more) {
  const res = await fetch(`/api/tv/${path}`, body && { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), ...more });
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
          const [device, less] = await Promise.all([tvPlayer(false), tvPlayer(true)]);
          const { key } = await call('app', { id: myID(), addresses: await addresses(), model: await model(), device, less }, { signal: asking.signal });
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

export function FromPhone({ id }) {
  const element = useRef();
  useEffect(() => play(element.current, id), []);
  return <div class="from-phone"><video ref={element} playsInline /><Screen /></div>;
}

const home = () => { if (/^#\/from-phone\//.test(location.hash)) location.replace('#/'); };

// play does what seer says until it is over, and returns how to end it.
function play(video, id) {
  let over = false;
  let content = ''; // the address of what plays, as seer knows it
  let ready = false; // it has begun
  let place = 0; // where it begins, until it has
  let broken = ''; // why it ended by itself
  let detach = () => {};
  let reload = () => {}; // loads it again from where it is
  let instead = () => {}; // ends the wait for a video that another one takes the place of

  const status = () => {
    const ended = broken || (video.ended && 'FINISHED') || '';
    const player = !content || ended ? 'IDLE' : !ready ? 'LOADING' : video.paused ? 'PAUSED' : video.readyState < 3 ? 'BUFFERING' : 'PLAYING';
    return { player, ended, position: (ready ? video.currentTime : place) || 0, content, hidden: document.hidden };
  };

  // One after the other, or an old state could come last.
  let telling = Promise.resolve();
  const tell = (more) => {
    telling = telling.then(async () => {
      for (let i = 0; i < 5 && !over; i++) {
        try { await call(`links/${id}`, { status: status(), ...more }); return; } catch (e) { if (e.status === 404) leave(); else await sleep(1000 * (i + 1)); }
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
  function leave() { over = true; home(); }

  const say = (type, more) => {
    if (type === 'DO' && more.action === 'stop') { end(); home(); return; } // Back works also without seer
    tell({ said: { type, ...more } });
  };
  connect({ video, say, players: {
    play: () => video.play().catch(() => {}), pause: () => video.pause(), seek: (t) => { video.currentTime = t; },
  } });

  // Before the keys below, which stop everything after them.
  const watch = follow(video, { tell: (what) => say('HAPPENED', { what }), again: (simpler) => reload(simpler) });

  const load = async ({ media, currentTime, autoplay }) => {
    detach(); instead();
    ready = false; broken = ''; place = currentTime || 0;
    content = media.contentId;
    begin(media, location.origin);
    const mine = content;
    let gone = () => {}, was = false; // whether it played before
    await new Promise((resolve, reject) => {
      instead = () => reject(new Error('something else plays'));
      const failed = (why) => {
        if (over || content !== mine) return;
        if (!ready && !was) { reject(new Error(why)); return; }
        broken = 'ERROR'; // it began, and then came something the TV can't play
        changed();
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
      reload = (simpler) => {
        if (over || broken || content !== mine || !ready) return;
        if (simpler) { failed('stuck'); return; } // seer sends another version
        place = video.currentTime;
        ready = false;
        detach();
        put(true);
      };
      put(autoplay);
    });
  };

  const run = async ({ id: done, message }) => {
    let error = '';
    try {
      switch (message.type) {
        case 'LOAD': await load(message); break;
        case 'PLAY': watch.by('the phone'); video.play().catch(() => {}); break;
        case 'PAUSE': watch.by('the phone'); video.pause(); break;
        case 'SEEK': video.currentTime = message.currentTime; break;
        case 'SEER': hear(message.message); break;
        case 'STOP': break;
        default: throw new Error('this page is too old for that');
      }
    } catch (e) { error = e.message || 'failed'; }
    await tell({ done, error });
    if (message.type === 'STOP') leave();
  };

  (async () => {
    for (let after = 0; !over;) {
      const asking = new AbortController(), late = setTimeout(() => asking.abort(), 40000);
      try {
        await shown();
        const res = await fetch(`/api/tv/links/${id}?after=${after}`, { signal: asking.signal });
        if (res.status === 404 || res.status === 401 || res.status === 403) { if (!over) leave(); return; }
        if (!res.ok) throw new Error(res.statusText);
        (await res.json()).orders.forEach((o) => { after = o.id; run(o); });
      } catch { if (!over) await sleep(2000); } finally { clearTimeout(late); }
    }
  })();

  const events = ['play', 'pause', 'playing', 'waiting', 'seeked', 'ended'];
  events.forEach((e) => video.addEventListener(e, changed));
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
    clearInterval(beat);
    document.removeEventListener('visibilitychange', hide);
    removeEventListener('pagehide', end);
    kinds.forEach((k) => removeEventListener(k, key, true));
    document.body.classList.remove('playing');
  };
}
