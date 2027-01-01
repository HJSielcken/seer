// seer as an app for Linux (desktop/): this web app in a window of its own, where mpv plays the
// videos. mpv draws under the page, which is see-through there, and this is how the player of
// the web app steers it: as if it were a <video>.
export const desktop = window.seerDesktop || null;

// thisComputer is what seer knows it by. mpv has no cookies, so it gets a link.
export const thisComputer = () => ({ kind: 'desktop', name: desktop.computer || 'Linux', openLink: true });

// mpvPlayer is what mpv takes: every file as it is, with any of its tracks. The lists are for
// what Jellyfin converts anyway, for a lower quality.
export const mpvPlayer = () => ({
  ...thisComputer(), mpv: true,
  containers: ['mp4', 'mkv', 'webm', 'ts', 'avi'],
  video: ['h264', 'hevc', 'av1', 'vp9', 'vp8'],
  audio: ['aac', 'mp3', 'opus', 'vorbis', 'flac', 'ac3', 'eac3', 'dts', 'truehd'],
  hdr: true, dolbyVision: desktop.dolbyVision, channels: 8,
});

// ---------------------------------------------------------------- the whole screen

// A page can only fill the window here, so the window does it.
const listeners = new Set();
let full = false;
if (desktop) {
  desktop.on.full = (is) => { if (is !== full) { full = is; listeners.forEach((f) => f()); } };
  addEventListener('keydown', (e) => { if (e.key === 'F11') { e.preventDefault(); desktop.fullScreen(!full); } });
}

export const isFull = () => (desktop ? full : !!document.fullscreenElement);
export const leaveFull = () => (desktop ? desktop.fullScreen(false) : document.exitFullscreen());
export function onFull(f) {
  listeners.add(f);
  document.addEventListener('fullscreenchange', f);
  return () => { listeners.delete(f); document.removeEventListener('fullscreenchange', f); };
}

// ---------------------------------------------------------------- back and forward

// Alt with left and right goes through the pages, as browsers do by themselves. Before the
// first page is the one that asks for the address (desktop/start), so back stops there: only
// that first page has no from (useRoute in hooks.js).
if (desktop) {
  addEventListener('keydown', (e) => {
    const way = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!way || !e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault(); // also for a slider
    if (!e.repeat && (way > 0 || history.state?.from)) history.go(way);
  });
}

// ---------------------------------------------------------------- the video

let count = 0; // of the videos, to tell news of the one before apart
let sound = { volume: 1, muted: false }; // also for the next episode
let last = Promise.resolve();
// One after the other, as they come.
const send = (does) => { last = last.then(does).catch((e) => console.warn('mpv:', e)); };

// Behind this many seconds before the end, it didn't end but break off.
const nearEnd = 20;

// MpvVideo has what the player uses of an HTMLVideoElement.
export class MpvVideo extends EventTarget {
  #s = null; // what mpv said last
  #n = 0;
  #paused = true;
  #time = 0;
  #aim = null; // where somebody jumped to, until mpv is there
  #failed = null;
  networkState = 0;

  constructor() {
    super();
    desktop.on.video = (s) => this.#news(s);
  }

  // open plays what seer gave, and returns how to end it.
  open(p, failed) {
    const n = ++count;
    const embedded = (list, index) => p.direct && list.some((t) => t.index === index);
    this.#n = n; this.#s = null; this.#failed = failed; this.#aim = null; this.#paused = true;
    this.#time = p.position || 0;
    this.length = p.duration;
    send(() => desktop.load({
      n, url: p.url, start: this.#time,
      // Of a conversion there is only one, and text is for the page to write.
      audio: embedded(p.audioTracks, p.audio) ? p.audio : null,
      subtitle: embedded(p.subtitles.filter((t) => t.image), p.subtitle) ? p.subtitle : null,
    }, true));
    send(() => desktop.set(sound));
    return () => { if (this.#n === n) { this.#n = 0; this.#s = null; this.#say('emptied'); send(() => (count === n ? desktop.stop() : null)); } };
  }

  #say(...names) { names.forEach((name) => this.dispatchEvent(new Event(name))); }

  #news(s) {
    if (s.n !== this.#n) return;
    const was = this.#s || {};
    this.#s = s;
    if (s.error) {
      if (!was.error) this.#failed(s.error === 'loading failed' ? 'The video stopped coming.' : 'mpv can\'t play the video.', s.error !== 'loading failed' && `mpv: ${s.error}`);
      return;
    }
    // What mpv says just after a jump may still be of before.
    const there = this.#aim && s.ready && (Math.abs(s.time - this.#aim.to) < 2 || Date.now() > this.#aim.until);
    if (there) this.#aim = null;
    if (!this.#aim) this.#time = s.time;
    if (s.ready && !was.ready) this.#say('loadedmetadata', 'loadeddata');
    if (s.ended && !was.ended) {
      if ((this.length || s.duration) - s.time > nearEnd) { this.#failed('The video stopped coming.'); return; }
      this.#paused = true;
      this.#say('pause', 'ended');
      return;
    }
    // Something else than this page paused it.
    if (s.ready && s.paused !== was.paused && s.paused !== this.#paused && was.paused !== undefined && !s.ended) { this.#paused = s.paused; this.#say(s.paused ? 'pause' : 'play'); }
    if (s.waiting !== was.waiting) this.#say(s.waiting ? 'waiting' : 'canplay', ...(!s.waiting && !s.paused ? ['playing'] : []));
    this.#say('timeupdate', ...(there ? ['seeked'] : []));
    if (s.buffered !== was.buffered) this.#say('progress');
  }

  get readyState() { return !this.#s?.ready ? 0 : this.#s.waiting ? 2 : 4; }
  get paused() { return this.#paused; }
  get ended() { return !!this.#s?.ended; }
  get duration() { return this.#s?.duration || NaN; }
  get videoWidth() { return this.#s?.width || 0; }
  get videoHeight() { return this.#s?.height || 0; }
  get decoder() { return this.#s?.decoder || ''; }
  get buffered() { const end = this.#s?.buffered || 0; return { length: end ? 1 : 0, start: () => 0, end: () => end }; }
  getVideoPlaybackQuality() { return { totalVideoFrames: this.#s?.frames || 0, droppedVideoFrames: this.#s?.dropped || 0 }; }

  get currentTime() { return this.#time; }
  set currentTime(to) {
    this.#time = to;
    this.#aim = { to, until: Date.now() + 1500 };
    send(() => desktop.set({ position: to }));
    this.#say('timeupdate');
  }

  play() {
    if (this.ended) this.currentTime = 0;
    if (this.#paused) { this.#paused = false; send(() => desktop.set({ paused: false })); this.#say('play'); }
    return Promise.resolve();
  }

  pause() {
    if (this.#paused) return;
    this.#paused = true;
    send(() => desktop.set({ paused: true }));
    this.#say('pause');
  }

  #sound(more) { sound = { ...sound, ...more }; send(() => desktop.set(more)); this.#say('volumechange'); }
  get volume() { return sound.volume; }
  set volume(volume) { this.#sound({ volume }); }
  get muted() { return sound.muted; }
  set muted(muted) { this.#sound({ muted }); }

  set fill(fill) { send(() => desktop.set({ fill })); }
}
