// seer on an LG TV. The app on the TV (webos/) opens this web app, so it is the
// same one with another player, bigger text (webos.css) and a remote instead of a
// mouse (arrows.js). web/tv is something else: the player for a Chromecast.
// That player looks and works the same, so it is on a TV too (web/tv/index.html).
import { desktop } from './desktop.js';

export const onTV = !!window.seerCast || /Web0S|webOS/i.test(navigator.userAgent);

if (onTV) document.documentElement.classList.add('on-tv');

// The keys of the remote that a browser has no name for.
const keys = { 461: 'Back', 415: 'Play', 19: 'Pause', 413: 'Stop', 417: 'Forward', 412: 'Rewind', 10252: 'PlayPause' };
export const remoteKey = (e) => keys[e.keyCode] || { GoBack: 'Back', MediaPlay: 'Play', MediaPause: 'Pause', MediaStop: 'Stop', MediaFastForward: 'Forward', MediaRewind: 'Rewind', MediaPlayPause: 'PlayPause' }[e.key];

const system = () => window.webOSSystem || window.PalmSystem;

// leave asks to close the app, as the Back button does on the first page of any.
export const leave = () => { if (system()?.platformBack) system().platformBack(); else window.close(); };

// otherAddress goes back to the page of the app that asks where seer is. It is
// right before seer's own first page, which navigation counts from.
export const otherAddress = () => (desktop ? desktop.otherAddress() : history.go(-1 - (window.navigation?.currentEntry?.index ?? history.length - 2)));

// luna asks one of the TV's own services something. It gives {} when there is no answer.
function luna(uri, question) {
  const Bridge = window.WebOSServiceBridge || window.PalmServiceBridge;
  if (!Bridge) return Promise.resolve({});
  return new Promise((resolve) => {
    const bridge = new Bridge();
    bridge.onservicecallback = (answer) => { try { resolve(JSON.parse(answer) || {}); } catch { resolve({}); } };
    setTimeout(() => resolve({}), 1500);
    bridge.call(`luna://${uri}`, JSON.stringify(question));
  });
}

// config asks the TV what it is.
const config = async (configNames) => (await luna('com.webos.service.config/getConfigs', { configNames })).configs || {};

// addresses are those of the TV in its network, by which seer knows which TV this is.
export async function addresses() {
  const { wired, wifi } = await luna('com.webos.service.connectionmanager/getStatus', {});
  return [wired, wifi].filter((x) => x?.state === 'connected' && x.ipAddress).map((x) => x.ipAddress);
}

// model is such as "OLED55C34LA", or "" when the TV doesn't say.
export async function model() {
  named ||= luna('com.webos.service.tv.systemproperty/getSystemInfo', { keys: ['modelName'] });
  return (await named).modelName || '';
}
let named;

let asked;

// tvPlayer is what LG's own player takes (webostv.developer.lge.com, AV Format).
// Not every model has DTS, and none says so: Jellyfin converts that sound and
// leaves the picture alone. With less, it stays with what every TV plays, for a
// file that didn't start. With redraw a stream gets another picture too.
export async function tvPlayer(less, redraw = false) {
  asked ||= config(['tv.model.supportDolbyVisionHDR', 'tv.model.supportHDR']);
  const has = await asked;
  return {
    name: 'LG TV', openLink: true,
    containers: less ? ['mp4'] : ['mp4', 'mkv', 'webm', 'ts'],
    video: ['h264', 'hevc', 'vp9', 'av1'],
    audio: less ? ['aac'] : ['aac', 'mp3', 'ac3', 'eac3', 'opus'],
    hdr: has['tv.model.supportHDR'] !== false,
    dolbyVision: has['tv.model.supportDolbyVisionHDR'] === true,
    channels: less ? 2 : 6,
    redraw,
  };
}
