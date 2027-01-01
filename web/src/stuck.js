// LG's player can stop in the middle of a video without an error: it shows a still
// picture, or it is paused and Play does nothing. This tells seer about every pause and
// stop, for the player of the app on an LG TV (player.jsx) and for what a phone sends
// there (from-phone.jsx), as nobody can look inside a TV.
//
// It only does something about them for somebody who pressed Play or jumped:
// - A proxy such as nginx lets go of a connection that takes nothing for a minute, and a
//   paused TV takes nothing. LG's player then may ask for the whole file from the start and
//   read all of it up to where it was, which takes minutes. After a jump it asks for the
//   right part. So Play after a long pause jumps a second back.
// - When the video stands still soon after Play or a jump with nothing ready, it jumps a
//   second back too, and when that doesn't help it loads the video again. Each once.
const patience = 6; // seconds that Play may do nothing
const enough = 5; // seconds of the video that are ready, or it waits for those
const most = 60; // things to tell of one video
const dropped = 45000; // milliseconds of a pause after which the connection may be gone
const soon = 60; // seconds after Play or a jump in which a stop has to do with that
const empty = 4; // seconds that it may stand still then with nothing ready
const longer = 12; // the same, once it jumped for that

const lately = 1000; // milliseconds in which a button causes something

// follow watches a video. It returns how to end that, and by(who), for just before
// something else than a button of the TV plays or pauses it. tell(text) is for the log of
// seer. again() has to load the same video again from where it is.
export function follow(video, { tell, again }) {
  let input = '', inputAt = 0; // the last button, until it did something
  let last = -1, still = 0; // where it was, and for how many seconds
  let trying = false; // somebody pressed Play and it doesn't move yet
  let told = 0;
  let moved = false; // it has played since it was loaded
  let since = 0; // when it was paused
  let armed = 0, tried = 0; // seconds left of soon, and what was done since: 1 jumped, 2 loaded
  let own = false; // the jump that comes is from here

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
    since = Date.now();
    say(`paused by ${cause()}`);
  };
  const jump = (why) => { say(`${why}, so it jumps a second back`); own = true; video.currentTime = Math.max(0, video.currentTime - 1); };
  const arm = () => { armed = soon; tried = 0; };
  const plays = () => {
    if (!video.readyState) return;
    trying = pressed(); still = 0;
    say(`play by ${cause()}`);
    if (!moved) return;
    arm();
    // Only a file is one long answer: pieces are asked for one by one.
    if (since && Date.now() - since > dropped && !/\.m3u8/.test(video.currentSrc)) jump('the pause was long');
    since = 0;
  };
  // A jump changes the time too, but that isn't playing.
  const jumps = () => {
    last = video.currentTime;
    if (own) { own = false; return; }
    if (!moved) return;
    still = 0;
    say('jumped');
    arm();
  };
  const loads = () => { moved = false; own = false; since = 0; last = -1; };

  const look = () => {
    const now = video.currentTime;
    if (armed) armed--;
    if (now !== last || !video.readyState || video.ended || document.hidden || (video.paused && !trying)) {
      if (now !== last && last >= 0 && video.readyState && !video.paused) { trying = false; moved = true; }
      if (still >= 3 && now !== last && video.readyState) say(`goes on after ${still} seconds`);
      last = now; still = 0;
      return;
    }
    still++;
    if (still === 3) say('stands still');
    if (!video.paused && moved && video.readyState < 3 && ready() < 3 && (armed || tried)) { // a second back may be ready
      if (!tried && still >= empty) { tried = 1; still = 0; jump('nothing comes in'); return; }
      if (tried === 1 && still >= longer) {
        tried = 2; still = 0; trying = false;
        say('still nothing comes in, so the video is loaded again');
        again();
        return;
      }
    }
    if (still < patience || !trying || (ready() < enough && !video.paused)) return; // it may only wait for more of the video
    say('Play did nothing, so the video is loaded again');
    still = 0; trying = false; last = -1;
    again();
  };

  addEventListener('keydown', key, true);
  addEventListener('click', click, true);
  video.addEventListener('pause', paused);
  video.addEventListener('play', plays);
  video.addEventListener('seeking', jumps);
  video.addEventListener('emptied', loads);
  const t = setInterval(look, 1000);
  const stop = () => {
    clearInterval(t);
    removeEventListener('keydown', key, true);
    removeEventListener('click', click, true);
    video.removeEventListener('pause', paused);
    video.removeEventListener('play', plays);
    video.removeEventListener('seeking', jumps);
    video.removeEventListener('emptied', loads);
  };
  return { stop, by };
}
