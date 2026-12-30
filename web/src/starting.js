// A browser can say that it plays something and then not start, without an error: the
// spinner stays, or there is sound without a picture. This looks at a video until it
// really plays, and calls stuck(why) once when that doesn't happen.
const patience = 15; // seconds with some of the video there
const forData = 60; // seconds without: Jellyfin may take long to begin

// A torrent can come in slowly, so then it is patient for as long as without data.
export function watchStart(video, stuck, slow) {
  let last = -1, moves = 0, waits = 0;
  const frames = () => video.getVideoPlaybackQuality?.().totalVideoFrames ?? 1;
  const timer = setInterval(() => {
    // A page that nobody sees may not draw, and with enough there it waits for a press on Play.
    if (document.hidden || (video.paused && video.readyState > 2)) { last = video.currentTime; return; }
    const step = video.currentTime - last;
    if (last >= 0 && !video.paused && step > 0 && step < 5) moves++; // more is a jump
    last = video.currentTime;
    if (moves > 1 && frames() > 0) { stop(); return; }
    if (++waits < (video.buffered.length && !slow ? patience : forData)) return;
    stop();
    stuck(`${moves > 1 ? 'no picture' : 'does not start'} after ${waits} seconds, ${video.buffered.length ? 'with' : 'without'} data, state ${video.readyState}/${video.networkState}`);
  }, 1000);
  const stop = () => clearInterval(timer);
  return stop;
}
