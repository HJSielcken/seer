# Playing

Watching in the browser and on a TV.

A title that Jellyfin has gets **Play**, or **Resume** when you are halfway. Home
starts with what you were watching. seer keeps where you are in your own Jellyfin
account, so it doesn't matter where you go on. The local `admin` account has none and
remembers nothing.

Whoever manages the library can switch a title between **Watch** and **Manage**.
Everybody else only sees what there is to watch or request.

- People need the permission **Watch** to play in the browser and **Cast** to play on
  a TV. Administrators have both. Give them under Users, or to everybody new under
  Settings → Users.
- Jellyfin sends the video, and converts only what the screen can't play. **Playback
  details** in the player (or `i`) and in the remote of a TV say what is converted and
  why. Converting 4K takes a strong server or hardware conversion in Jellyfin.
- seer passes the video on, so the browser never gets a key or address of Jellyfin.
- Subtitles have a size and a height on the screen that count everywhere. Drag the text
  up or down, or use the subtitle button. The text never stands halfway in a black bar.
- System shows what is playing and can stop it.

Keys: space or `k` play and pause, arrows and `j` `l` go back and on, `f` full screen,
`m` sound, `c` subtitles, `+` `-` their size, Page Up and Page Down their height, `n`
next episode, `i` details.

## On a TV

This works with a Chromecast and with TVs that have Google Cast, from every browser,
also Firefox and Safari: seer talks to the TV itself. seer has to reach the TV on
port 8009, and the TV has to reach seer. There are two ways to run it in a container:

- **`network_mode: host`.** seer finds the TVs by itself. The other containers
  can't be reached by name then: fill in `http://<address of the server>:8096` for
  Jellyfin, and the same for qBittorrent and FlareSolverr, whose ports have to be
  open. `ports:` does nothing in this mode; `SEER_LISTEN` (such as `:8585`) sets the
  port.
- **The normal network.** seer can't find TVs, so give their addresses under
  Settings → Playing, or as `SEER_CHROMECASTS`. Let your router always give a TV the
  same address. Also fill in **Address of seer for TVs**, such as
  `http://192.168.1.10:8484`, which only the TVs in that list use. Every other TV uses
  the public URL.

**Play on TV** always asks which TV, also when there is only one. Devices without a
screen, such as a Chromecast Audio, a speaker or a group of them, are left out.

**Chrome** can also cast by itself: Play on TV → Find a TV (or Another TV). That works
for TVs that seer can't reach, such as at somebody else's home, and those get the video
from the public URL. It needs an `https` address for seer. The remote, the subtitles
and Continue watching work the same. The TV plays on when you close Chrome, but the
next episode and the remote need a page of seer open in it.

The address a TV gets starts with `/play/`, works for that title alone and stops
working when the TV does. With a sign-in in front of seer (Authelia, Cloudflare
Access), TVs that use the public URL need `/play/` to go without. A proxy should not
save up answers there or under `/api/play/` (`proxy_buffering off;` in nginx, though
seer also asks it not to).

seer first sends the original, with HDR and Dolby sound where the model should play
that, and a simpler version when the TV can't. What Google's player can show depends
on the TV.

## Streaming in the browser (experiment)

With **Settings → General → Stream in the browser** on, Pick download has a
Stream button next to Download. It plays the release right away, while it comes
in. qBittorrent has no part in it and nothing is written to disk: the browser is
the torrent client.

A browser can't connect to peers itself, so seer does two small things for it:
it asks the trackers for peers, and it passes bytes on between the page and the
peers, over plain requests that work through any reverse proxy. Choosing and
checking the pieces and playing them happens in the page. Dolby sound (AC-3 and
E-AC-3) is converted there too, with WebAssembly.

- Peers see the address of your server, as with qBittorrent. All data goes
  through your connection twice: in from the peers and out to the browser.
- Nothing is uploaded to other peers, and only peers that trackers and other
  peers know are found (no DHT).
- The video is not converted, so the browser has to know it. x264 plays
  everywhere, x265 only in some browsers. DTS and TrueHD have no sound, and
  subtitles inside the file are not shown.
- It needs HTTPS (or localhost), because browsers only check pieces there.
- People need the *Manage library* permission, as for Download.
