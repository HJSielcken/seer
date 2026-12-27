// LG's player can stop in the middle of a video without an error: it shows a still
// picture, or it is paused and Play does nothing. This notices that, for the player of
// the app on an LG TV (player.jsx) and for what a phone sends there (from-phone.jsx),
// and tells seer about every pause and stop, as nobody can look inside a TV.
const patience = 6; // seconds that a video with enough of it ready may stand still
const enough = 5; // seconds that are ready
const near = 15; // seconds: sticking again within this is the same place
const most = 60; // things to tell of one video

const lately = 1000; // milliseconds in which a button causes something

// follow watches a video. It returns how to end that, and by(who), for just before
// something else than a button of the TV plays or pauses it. tell(text) is for the log of
// seer. again(simpler) has to load the video again from where it is, and with simpler as
// a version that is easier to play: the same place got it stuck before.
export function follow(video, { tell, again }) {
  let input = '', inputAt = 0; // the last button
  let last = -1, still = 0; // where it was, and for how many seconds
  let trying = false; // somebody pressed Play and it doesn't move yet
  let stuckAt = -Infinity, told = 0;

  const place = () => { const t = Math.floor(video.currentTime); return `${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`; };
  const ready = () => {
    const { buffered, currentTime } = video;
    for (let i = 0; i < buffered.length; i++) if (buffered.start(i) <= currentTime + 1 && buffered.end(i) >= currentTime) return Math.round(buffered.end(i) - currentTime);
    return 0;
  };
  const say = (what) => { if (told++ < most) tell(`${what} at ${place()}, ${ready()} seconds ready, state ${video.readyState}/${video.networkState}`); };
  const cause = () => (document.hidden ? 'another app in front' : Date.now() - inputAt < lately ? input : 'no button of the TV');

  const by = (who) => { input = who; inputAt = Date.now(); };
  const click = (e) => { if (e.detail) by('the pointer'); }; // without it a script did it, for a key
  const key = (e) => { if (!e.repeat) by(`${e.key} ${e.keyCode}`); };
  const paused = () => {
    if (video.ended || !video.readyState) return;
    say(`paused by ${cause()}`);
    // By the TV itself, right after Play: that is no pause somebody wanted.
    if (document.hidden || Date.now() - inputAt < lately) trying = false;
  };
  const plays = () => { if (!video.readyState) return; trying = true; still = 0; say(`play by ${cause()}`); };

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
    if (still < patience || (ready() < enough && !video.paused)) return; // it may only wait for more of the video
    const simpler = Math.abs(now - stuckAt) < near;
    say(simpler ? 'stuck again, so a simpler version' : 'stuck, so once again');
    stuckAt = now; still = 0; trying = false; last = -1;
    again(simpler);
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
