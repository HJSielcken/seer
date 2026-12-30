// Before every page: what it can ask of the window around it. web/src/desktop.js uses this.
(() => {
  if (window.top !== window) return;
  const ask = (name, args) => window.__TAURI_INTERNALS__.invoke(name, args);
  window.seerDesktop = {
    ...__ABOUT__,
    on: {}, // video(state) and full(is), from src/player.rs and src/main.rs
    load: (wish, paused) => ask('load', { wish, paused }),
    set: (change) => ask('set', { change }),
    stop: () => ask('stop'),
    fullScreen: (on) => ask('full_screen', { on }),
    otherAddress: () => ask('other_address'),
  };
})();
