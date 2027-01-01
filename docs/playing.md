# Playing

Watching in the browser and on a TV.

A title that Jellyfin has gets **Play**, or **Resume** when you are halfway. Home
starts with what you were watching. seer keeps where you are in your own Jellyfin
account, so it doesn't matter where you go on. The local `admin` account has none and
remembers nothing.

Whoever manages the library can switch a title between **Watch** and **Manage**.
Everybody else only sees what there is to watch or request.

- People need the permission **Watch** to play in the browser and **Play on TV** to play on
  a TV. Administrators have both. Give them under Users, or to everybody new under
  Settings → Users.
- Jellyfin sends the video, and converts only what the screen can't play. **Playback
  details** in the player (or `i`) and in the remote of a TV say what is converted and
  why. Converting 4K takes a strong server or hardware conversion in Jellyfin.
- Some browsers say that they can play a file and then don't. When the original doesn't start
  within 15 seconds (60 when nothing of it came in), or breaks, seer lets Jellyfin convert the
  picture, and the log has a line `a browser could not show the video` with why. Choose
  **Original** under Quality to try it again.
- seer passes the video on, so the browser never gets a key or address of Jellyfin.
- Subtitles have a size, a height, a font, a colour, an outline, a shadow and a background,
  which count everywhere. Drag the text up or down, or use **Adjust** and **Style** behind
  the subtitle button. The height is a part of the picture, without black bars, so it is the
  same for every movie, and the text never stands in a bar. Google's player on a
  Chromecast has its own fonts and shows an outline or a shadow, not both.
- A subtitle that comes too early or too late gets a **Delay** under **Adjust**, in steps
  of a tenth of a second. It counts for that subtitle of that file alone, and seer
  remembers it for the next time, on any screen. Subtitles made of pictures can't have one.
- seer remembers which subtitle you chose for a file, or that you wanted none, also on
  another screen. In a series it counts for the whole season, until you choose another
  one. An episode without that subtitle gets another in the same language. One you download
  or clean while you watch counts for that episode alone. Another season or title starts
  with the language you chose last.
  With several subtitles in that language it takes the file named after the video with only
  the language behind it (`<video>.en.srt`), which is also the one seer cleans and edits.
- **Download** in the same panel finds another subtitle for what is playing, and
  **Remove HI tags** takes out what is for the hearing-impaired
  ([more](subtitles.md)). The player waits meanwhile, and shows the new text
  right away. Both are in the remote too, for people who may manage the library. A TV
  that plays with Google's player loads the video again at the same place for it.
- On a phone the player opens on its side. Tap the picture for the play button in the middle. Swipe up or down over the picture: on the left
  for brightness, on the right for volume. **Fill the screen** cuts off the edges of the
  picture so no black bars are left, until you show the whole picture again. In a browser a
  page can only darken the picture, not the screen, and an iPhone doesn't let a page turn
  the screen or change the volume.
- **Skip intro**, **Skip recap** and **Skip credits** show while there is something to
  skip. The button goes after 5 seconds, or with Back (Escape on a keyboard); after those
  5 seconds it is there again whenever the buttons of the player are. When the credits of an episode begin, the next one starts after 10 seconds, unless
  you press **Not now** or Back (Escape on a keyboard). A TV gets these buttons in its remote. With
  [seer's own player](#seers-own-player-on-the-tv) they are on the TV itself too, and
  the next episode starts there after 10 seconds as well; Google's player plays the
  credits to the end. Jellyfin (10.10 or newer) has to know where these parts are, which
  takes a plugin such as Intro Skipper. Without it the countdown comes in the last 15
  seconds of an episode. Such a plugin can put the credits too early. So when they are
  longer than in the other episodes of the season, seer takes their usual length, and it
  waits for the last words in a subtitle file next to the video. The log has a line
  `next episode` with what it went by.
- What plays is also in the notifications and on the lock screen of your phone, with its
  buttons. In the app that works for a TV you play on too, where the volume buttons of the
  phone then set the volume of the TV. A browser only shows what it plays itself. When you
  leave the app the video pauses; from the notification it goes on, as sound.
- System shows what is playing and can stop it.

Keys: space or `k` play and pause, whichever button you are at, arrows and `j` `l` go back and on, `f` full screen, `z` fill the screen,
`m` sound, `c` subtitles, `+` `-` their size, Page Up and Page Down their height,
`g` `h` earlier and later, `n` next episode, `s` skip, `i` details. With a mouse, a click on the picture
pauses and a double click is for the full screen. In the Android app, which always fills the screen, a double tap
goes back or on, and space on a keyboard works too.

## Streaming a torrent

**Stream** on the page of a movie, series or episode that isn't in the library plays a torrent
while it comes in, in the browser, the Android app, the app for Linux, the app for LG TVs and on a TV from your phone. You choose the
torrent: those that suit your device come first, the best of them on top. In the player,
**Torrent** shows how it does and lets you take another one, from where you are. The remote and the
app on an LG TV have it too: there the old one plays until the new one can. A Chromecast has it only on the remote.

A series you have a part of gets the button once you have seen what you have before the missing episode.
Until then you stream that episode from the list under its season.

- People need the permission **Stream**, besides **Watch** or **Play on TV**. Administrators
  have it. Settings → Playback turns it off for everybody.
- Nothing is stored on the server. A part of the video is in memory, 1 GB per stream (set it under
  **Streaming limits**), and less when the server has little left. In that part you jump at once,
  and while you pause it fills. For a jump to elsewhere the torrent has to bring that part first, which takes a
  few seconds or more.
- Two streams can run at once. One stops fetching the moment somebody quits, and a minute later it is gone.
- A stream fills its memory as fast as your connection goes. When that slows down the rest of the house, set
  a speed limit in qBittorrent: streams keep to it too, also to its alternative one, unless you turn that off under
  **Streaming limits**. The video needs its bit rate: 8 Mbps is 1000 KB per second.
- What your device doesn't play, seer converts while it comes in: another kind of file (which is no work), the
  sound, or the picture, to at most 1080p without HDR. The list says which. Those that keep their picture are on
  top, as they start sooner and look best. A name doesn't tell everything, so seer decides once it starts.
  **Playback details** tell what it made of it.
- Converting the picture takes a graphics chip of Intel or AMD in the server, which seer needs to get
  ([how](install.md#the-graphics-chip)). Without one the processor does it, and the list warns that this may go too
  slow. It doesn't show Dolby Vision without an HDR10 layer on a device that lacks Dolby Vision: those are at the bottom.
- **Quality** makes the picture smaller, for a slow connection to your server, and you can choose another sound track.
- seer connects to others by itself, not through qBittorrent. They see the address of your server, as they do for a
  download, and get a little back while you watch (at most 512 KB per second). If qBittorrent goes through a
  VPN, a stream doesn't, unless seer does too. To reach more people,
  [open a port](install.md#a-port-for-streams).
- Under **Subtitles** in the player are those in the video and those that come with the torrent. **Download** finds
  others, or takes your own `.srt` file, and **Remove HI tags** takes out what is for the
  hearing-impaired from any of them, also from the lines that come in later. All of it is gone with the stream. Those in the video come in along with it, so
  after a jump they can take a few seconds. Subtitles that are pictures, as on a Blu-ray, can't be shown.
- What you stream is in **Continue watching** too, whether it is in the library or not. It goes on with the same torrent
  where you were, and when nobody has that one any more you choose another. After an episode it has the next one, from the
  day it is out: with the same torrent when that has the whole season, else you choose one. Once you watch the title from the library, that counts.
  The player itself has no next episode for a stream yet.

## The app for an LG TV

seer has an app for LG TVs with webOS 24 and newer. It opens the web app of your own seer, made
for a TV and a remote, and plays with LG's own player: the original file, with HDR,
Dolby Vision and Dolby sound where the TV has them. When your server has a
new version, the TV gets it the next time you open seer, or asks to load it within a
minute or two while seer is open, once nothing plays. After Cancel it asks again a day later. **What's new** lists the changes.

LG's store doesn't have it, so you put it on the TV yourself, once:

1. Make a free account on LG's [developer site](https://webostv.developer.lge.com).
2. On the TV, install **Developer Mode** from LG's store, sign in with that account and
   turn on **Dev Mode Status**. The TV restarts. Then turn on **Key Server** there.
3. On a computer in the same network, with [Node.js](https://nodejs.org):

   ```sh
   npm install -g @webos-tools/cli
   ares-setup-device                  # add: a name such as tv, the address of the TV, port 9922, user prisoner
   ares-novacom --device tv --getkey  # asks for the passphrase the Developer Mode app shows
   ares-install --device tv nl.sielcken.seer_0.2.0_all.ipk
   ```

   The `.ipk` is with every [release](https://github.com/HJSielcken/seer/releases).
4. Open seer on the TV, fill in its address, and scan the QR code with a phone that is
   signed in, or enter the code it shows in Jellyfin (Quick Connect).

LG lets Developer Mode run for a limited time. Extend it in the Developer Mode app before
it runs out, or the TV removes seer.

| Remote | |
|---|---|
| Arrows | To the next button. In a video: back and on, and up or down for the buttons |
| OK | Opens it. In a video: play and pause |
| Left and right on Delay, Size, Font or another line | Changes it while you watch. **Subtitle delay** is a button of its own under the video |
| Hold OK | The menu of a title |
| Back | Closes what is open, or goes to the page before. In a video: first puts away the next episode or **Skip intro**, then hides the buttons |
| Play, pause, stop, rewind, forward | The same as on any player |

Home has what you were watching and the newest series and movies. **Series** and **Movies**
are in the menu on the left (Left from the first column), and everything for managing seer
is under **More**.

DTS sound is converted, as most LG TVs can't play it.

### Playing on it from a phone or browser

An LG TV with this app is in the list of TVs, and Play there goes to the app: LG's own
player plays the original file, instead of what Google Cast can take. The remote, the
subtitles, the next episode and the buttons on the TV are the same as for any TV.

- Open seer once on the TV after you installed or updated it, with somebody signed in who has the
  permission **Watch**. From then on seer knows that the TV has the app.
- What somebody started on the TV itself can be steered too. Under **Devices** stands what
  each TV plays. Choose the TV and its remote opens, while the video plays on. From then on that
  phone or browser has the bar and the remote, and in the app the notification, until you choose
  **This device** again. Where you were is kept for who is signed in on the TV.
- While seer is open on the TV, the video starts there right away. Otherwise seer opens it, and turns
  the TV on when that is off but still in the network. The first time the TV asks whether seer may
  connect: say yes with its remote. After a no, seer asks again after a month.
- seer has to reach the TV on port 3001 for that, and for the volume. Without it the app still
  plays what you send while it is open.
- A TV that has Google Cast as well is in the list once. When the app doesn't open, seer casts to
  the TV as before, and tries the app again after 5 minutes.
- Where you were is kept for who pressed Play on the phone, not for who is signed in on the TV.
- When the network drops or seer restarts, the video plays on from what the TV already has, and goes
  on from the same place once seer is back. Phones can steer it again within seconds.
- A TV that waits long for a video after a pause or a jump may get it with a detour, such as Cloudflare
  and a proxy. nginx lets go of a paused video after a minute (`send_timeout`). Have the TV use the address of
  seer in your own network: press **Other address** while the app on the TV connects.
- When playing on TVs is off in the settings, or seer doesn't know the address of the TV, the app on
  the TV plays by itself and phones don't see it.

## The app for Debian and Ubuntu

A browser plays few kinds of files, so for a film in 4K with HDR or Dolby sound Jellyfin often
has to convert. The app for Linux opens the web app of your own seer in a window of its own, and
mpv plays the videos there: the original file, with every kind of sound, every sound track and
subtitles made of pictures. The graphics card decodes it where it can. On a screen without
HDR mpv turns HDR into normal colours.

1. Get `seer-desktop_<version>_amd64.deb` from the
   [releases](https://github.com/HJSielcken/seer/releases). It needs Ubuntu 24.04 or
   Debian 13, or newer, on a computer with an Intel or AMD processor.
2. `sudo apt install ./seer-desktop_<version>_amd64.deb`, which gets mpv and WebKit too.
3. Open seer from the menu and fill in the address of your seer. Sign in as in a browser.

The pages come from your server, so the app is always as new as that. Install a new one only
when a release has a `.deb` with another number.

The package was called `seer` up to 0.3.0. Debian and Ubuntu have another program by that name, which
`apt upgrade` put in its place. So once, before you install `seer-desktop`, run `sudo apt remove seer`,
which takes away whichever of the two you have. Your address and sign-in stay.

- It looks and works as the web app does, with the same keys, and `F11` or `f` for the full screen.
  `Alt+←` and `Alt+→` go back and forward through the pages.
- It is in the list **Devices** like a phone or browser: steer it from there, and have what plays go on on it or elsewhere.
- Under Quality you can still pick a lower one, for a slow connection. Then Jellyfin converts.
- Before mpv 0.42, which Debian 13 and Ubuntu 24.04 and 26.04 don't have yet, Jellyfin also
  converts Dolby Vision without HDR10 in the same file (profile 5), as its colours would be wrong.
- **Playback details** say whether the graphics card or the processor decodes the video.
- When a video doesn't play, `SEER_MPV_LOG=/tmp/mpv.log seer-desktop` in a terminal writes down what mpv says of it.

## Who watches what

**Playing now**, under System, tells what each device plays with, and on which one: Browser on
harmen-pc, Android on Pixel 9, webOS on Living room. A page can't see what its computer is
called, so seer asks the DNS server of its network, which at home mostly is the router, for the
name that goes with the address. Without a name it says the system: Browser on Windows.

That needs the address of the computer itself. Behind a reverse proxy, fill in
`SEER_TRUSTED_PROXY`. Who comes from outside your network has no name there.

## On a TV

An LG TV with seer's app plays [with that](#playing-on-it-from-a-phone-or-browser). The rest of
this is about Google Cast: a Chromecast and TVs that have it, from every browser,
also Firefox and Safari: seer talks to the TV itself. seer has to reach the TV on
port 8009, and the TV has to reach seer. There are two ways to run it in a container:

- **`network_mode: host`.** seer finds the TVs by itself. The other containers
  can't be reached by name then: fill in `http://<address of the server>:8096` for
  Jellyfin, and the same for qBittorrent and FlareSolverr, whose ports have to be
  open. `ports:` does nothing in this mode; `SEER_LISTEN` (such as `:8585`) sets the
  port.
- **The normal network.** seer can't find TVs, so give their addresses under
  Settings → Playback → Add TV by IP, or as `SEER_CHROMECASTS`. Let your router always give a TV the
  same address. The TVs get the video from the public URL (Settings → General).

The cast button at the top right of Home, or Devices in the menu, chooses where to
play: on this device, on a TV, or on another phone or browser where seer is open. Play, Resume and Play from the start then go there,
everywhere in seer. The button is filled while a TV is chosen, and it is there without a
TV too: it then says that none was found. Each browser and phone has its own choice, and
forgets a TV six hours after you last chose it or started something on it. Under a TV
stands what plays there and its model: webOS is seer's app on an LG TV, Chromecast is
Google Cast. Devices without a screen,
such as a Chromecast Audio, a speaker or a group of them, are left out.

The player and the remote have the same list. While something plays, choosing another device
pauses it at once and has it go on there. When that device doesn't answer, it stays paused where it was.

A phone or browser of your own that plays something works as a TV does: choose it under
**Devices** and its remote opens, while the video plays on. That device then has the bar, and in the app
the notification. A browser may want one press on Play on its own page first.

With an amplifier or soundbar behind the TV, that often sets the volume and the TV can't.
The remote then can't change the volume and says so, at the latest once you tried it.

**Chrome** can also cast by itself: the cast button → Find a TV (or Another TV). That works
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
that, and a simpler version when the TV can't. What the player can show depends on
the TV. TVs that aren't Google's own, such as LG's, get an MP4 in pieces that Jellyfin
makes, with the same picture and sound: LG's take over 20 seconds to open a large file, and
2 for pieces. When the TV can't play the pieces, it gets the file.

### seer's own player on the TV

Without more, a TV plays with Google's player. seer has one of its own, with **Skip
intro**, the countdown to the next episode and the subtitles as they look in the
browser. It looks as the player of the app for LG TVs, and works with the remote of the TV
as far as the TV passes its buttons on to what you cast; seer logs each one the first time
(`a button of the TV's remote`).

There is nothing to set up for it, but seer needs a public URL with `https` (Settings →
General), and `/play/` has to work there without a sign-in in front of it. The player is a page on
GitHub Pages, and a TV may refuse to let that open an address without `https`. Without such
a URL a TV plays with Google's player.

A TV that can't open it gets Google's player, and seer tries again after 5 minutes. That
is for the TVs seer casts to itself. The player loads the video from your public URL when
the TV doesn't let it use an address in your own network.
