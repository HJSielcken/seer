import { desktop } from './desktop.js';
import { fill, strings } from './strings.js';
import { onTV } from './webos.js';

// What this device is. A page can't see the name of the computer or phone.
export const ios = /iPhone|iPad/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);

// deviceName is such as "Firefox on Linux".
export function deviceName() {
  if (onTV) return 'LG TV';
  if (desktop?.computer) return desktop.computer;
  const ua = navigator.userAgent;
  const os = /iPad/.test(ua) || (ios && !/iPhone/.test(ua)) ? 'iPad' : /iPhone/.test(ua) ? 'iPhone' : /Android/.test(ua) ? 'Android'
    : /Windows/.test(ua) ? 'Windows' : /Mac/.test(ua) ? 'Mac' : /Linux|CrOS/.test(ua) ? 'Linux' : '';
  const browser = /Edg\//.test(ua) ? 'Edge' : /OPR\//.test(ua) ? 'Opera' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : 'Browser';
  return os ? `${browser} on ${os}` : browser;
}

// deviceLine tells what a device plays with, and on what: "Browser on harmen-pc". kind
// is android, browser, desktop, webos or chromecast. The same as deviceLine in Devices.kt.
export function deviceLine(kind, on = '') {
  const word = strings.play[kind] || strings.play.chromecast;
  if (!on.toLowerCase().includes(word.toLowerCase())) return on ? fill(strings.play.kindOn, { kind: word, name: on }) : word;
  return kind === 'webos' ? word : on; // "webOS TV" says no more, "Chromecast Ultra" does
}

// tvLine is that of a TV, under its name.
export const tvLine = (tv) => deviceLine(tv.kind, tv.model === tv.name ? '' : tv.model);

let made = '';
// myID is how seer knows this browser among the others.
export function myID() {
  try { made ||= localStorage.getItem('seer.device') || ''; } catch { /* without it a new one each time */ }
  if (!made) {
    made = [...crypto.getRandomValues(new Uint8Array(16))].map((b) => b.toString(16).padStart(2, '0')).join('');
    try { localStorage.setItem('seer.device', made); } catch { /* the same */ }
  }
  return made;
}

// The id of a phone or browser that has seer open starts with this among what Play goes to
// and what plays, where TVs are too.
export const onScreen = 'screen:';
export const isScreen = (id) => !!id?.startsWith(onScreen);
