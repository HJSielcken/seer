// seer's own player on a TV you cast to. Google's library talks to who casts and plays
// the video; what is over it is src/tv-player.jsx.
import { render } from 'preact';
import { startArrows } from '../src/arrows.js';
import { begin, connect, hear, onKey, Screen } from '../src/tv-player.jsx';
import '../src/fonts.css';
import '../src/style.css';
import '../src/webos.css';
import '../src/tv-player.css';
import './tv.css';

const space = 'urn:x-cast:nl.sielcken.seer';
const video = document.getElementById('video');
const say = (type, more) => { try { window.cast.framework.CastReceiverContext.getInstance().sendCustomMessage(space, undefined, { type, ...more }); } catch { /* nobody is connected */ } };

// reachable gives the address of the video that works from here. A page with
// https may not be allowed to open the plain address of seer in the same
// network. Then the video comes from seer's public URL. An older seer doesn't
// tell that one.
async function reachable(address, open) {
  const there = new URL(address);
  if (!open || there.origin === new URL(open).origin) return there.origin;
  const stop = new AbortController();
  const late = setTimeout(() => stop.abort(), 2500);
  try {
    await fetch(`${there.origin}/play/`, { mode: 'no-cors', signal: stop.signal });
    return there.origin;
  } catch { return new URL(open).origin; } finally { clearTimeout(late); }
}

function start() {
  const { framework } = window.cast;
  const context = framework.CastReceiverContext.getInstance();
  const { MessageType } = framework.messages;
  const players = context.getPlayerManager();
  connect({ video, players, say });
  players.setMediaElement(video);
  players.setMessageInterceptor(MessageType.LOAD, async (request) => {
    const { media } = request;
    const origin = await reachable(media.contentId, media.customData?.public), address = new URL(media.contentId);
    // contentId stays as seer gave it, as that is how seer knows it is its own.
    media.contentUrl = origin + address.pathname + address.search;
    begin(media, origin, /\.m3u8$/.test(media.contentId) ? media.contentUrl.replace(/[^/]*$/, '') : '');
    return request;
  });
  context.addCustomMessageListener(space, ({ data }) => hear(data));
  // seer has its own controls: none of Google's.
  try { framework.ui.Controls.getInstance().clearDefaultSlotAssignments(); } catch { /* an older library */ }
  const options = new framework.CastReceiverOptions();
  options.customNamespaces = { [space]: framework.system.MessageType.JSON };
  // An LG TV asked for three pieces of six seconds before it started, which for a film
  // in 4K is 70 MB. Two are enough to go on without a stop. A TV on which Google
  // plays HLS another way counts in seconds instead, 10 by itself.
  options.playbackConfig = new framework.PlaybackConfig();
  options.playbackConfig.autoResumeNumberOfSegments = 2;
  options.playbackConfig.autoResumeDuration = 5;
  context.start(options);
}

window.seerKey = onKey; // for index.html, which gets the keys before Google's library
render(<Screen />, document.getElementById('app'));
startArrows();
if (window.cast?.framework) start();
