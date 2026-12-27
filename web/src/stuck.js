// LG's player can stop in the middle of a video without an error: it shows a still
// picture, or it is paused and Play does nothing. This tells seer about every pause and
// stop, for the player of the app on an LG TV (player.jsx) and for what a phone sends
// there (from-phone.jsx), as nobody can look inside a TV. It does nothing about them by
// itself: only when somebody pressed Play and nothing happens, it loads the video again.
const patience = 6; // seconds that Play may do nothing
const enough = 5; // seconds of the video that are ready, or it waits for those
const most = 60; // things to tell of one video

const lately = 1000; // milliseconds in which a button causes something

// follow watches a video. It returns how to end that, and by(who), for just before
// something else than a button of the TV plays or pauses it. tell(text) is for the log of
// seer. again() has to load the same video again from where it is.
export function follow(video, { tell, again }) {
  let input = '', inputAt = 0; // the last button, until it did something
  let last = -1, still = 0; // where it was, and for how many seconds
  let trying = false; // somebody pressed Play and it doesn't move yet
  let told = 0;

  const place = () => { const t = Math.floor(video.currentTime); return `${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`; };
  const ready = () => {
    const { buffered, currentTime } = video;
    for (let i = 0; i < buffered.length; i++) if (buffered.start(i) <= currentTime + 1 && buffered.end(i) >= currentTime) return Math.round(buffered.end(i) - currentTime);
    return 0;
  };
  const say = (what) => { if (told++ < most) tell(`${what} at ${place()}, ${ready()} seconds ready, state ${video.readyState}/${video.networkState}`); };
  const pressed = () => Date.now() - inputAt < lately;
  // One press does one thing: what comes right after that, the TV did itself.
  const cause = () => { const who = document.hidden ? 'another app in front' : pressed() ? input : 'no button of the TV'; inputAt = 0; return who; };

  const by = (who) => { input = who; inputAt = Date.now(); };
  const click = (e) => { if (e.detail) by('the pointer'); }; // without it a script did it, for a key
  const key = (e) => { if (!e.repeat) by(`${e.key} ${e.keyCode}`); };
  const paused = () => {
    if (video.ended || !video.readyState) return;
    // By the TV itself, right after Play: that is no pause somebody wanted.
    if (document.hidden || pressed()) trying = false;
    say(`paused by ${cause()}`);
  };
  const plays = () => { if (!video.readyState) return; trying = pressed(); still = 0; say(`play by ${cause()}`); };

  const look = () => {
    const now = video.currentTime;
    if (now !== last || !video.readyState || video.ended || document.hidden || (video.paused && !trying)) {
      if (now !== last && last >= 0 && video.readyState) trying = false;
      if (still >= 3 && now !== last && video.readyState) say(`goes on after ${still} seconds`);
      last = now; still = 0;
      return;
    }
    still++;
    if (still === 3) say('stands still');
    if (still < patience || !trying || (ready() < enough && !video.paused)) return; // it may only wait for more of the video
    say('Play did nothing, so the video is loaded again');
    still = 0; trying = false; last = -1;
    again();
  };

  addEventListener('keydown', key, true);
  addEventListener('click', click, true);
  video.addEventListener('pause', paused);
  video.addEventListener('play', plays);
  const t = setInterval(look, 1000);
  const stop = () => {
    clearInterval(t);
    removeEventListener('keydown', key, true);
    removeEventListener('click', click, true);
    video.removeEventListener('pause', paused);
    video.removeEventListener('play', plays);
  };
  return { stop, by };
}
