# seer

A lightweight, single-container replacement for Sonarr, Radarr, Jellyseerr,
Prowlarr and (soon) Bazarr. Go backend, Preact UI, SQLite, qBittorrent,
Jellyfin. Torrents only.

## Status

| Phase | What | State |
|---|---|---|
| 1 | Go server, SQLite schema, settings, TMDB client | done |
| 2 | Discover/search, request movies or seasons, library, Jellyfin import | done |
| 3 | Indexers (YTS, EZTV, The Pirate Bay via apibay, LimeTorrents, 1337x, RuTracker, Torznab), release scoring, qBittorrent | done |
| 4 | Hardlink into `/data/Movies/Title (Year)` and `/data/Series/Title/Season N` (renaming optional, off), Jellyfin path refresh, remove after import, content blocking, 3-strike stall/import handling | done |
| 5 | Newest releases of the indexers, retries, blocked releases, free disk space | done |
| 6 | Subtitles (embedded English first, then OpenSubtitles, SubVault for series and YIFY Subtitles for movies) | done |
| 7 | Notifications (also when something breaks), better versions, release languages, backup and restore | done |
| 8 | Playing in the browser and on a Chromecast, going on where you were, watched marks | done |

Other sites can be added through a Torznab feed from Jackett or Prowlarr.

## How it works

1. **Request** a movie, or a show (future episodes, everything, or the
   seasons you pick), from Discover. seer stores it
   with its TMDB/IMDb/TVDB ids and the episode list.
2. **Search**: every enabled indexer is queried in parallel (by IMDb id where
   the site supports it, otherwise by title without accents, "&" and other signs;
   a season also as "Season 1" and "Season 01"). Each release is parsed (resolution, source, codec,
   season/episode) and checked against the quality profile: resolutions in
   order of preference (default 2160p then 1080p for movies, 1080p then 720p for TV), size limits per hour of running time, a good size that follows the resolution (smaller releases score lower), minimum seeders, blocked
   and preferred words, and the languages you accept. Cams are always rejected. A title can have its own
   resolutions instead.
3. For a finished season with nothing on disk seer prefers a **season pack**,
   otherwise it downloads single episodes. Unaired episodes are skipped.
4. The best release is sent to **qBittorrent** (category `movies` or
   `series`, so qBittorrent's category save paths apply; tag `seer-<id>`), and progress is polled every 10 seconds. Torrents that error
   are blocklisted and searched again.
5. When it finishes, the video files (samples ignored) and matching `.srt`
   sidecars are **hardlinked** into the library (copied if on another
   filesystem), Jellyfin is asked to rescan just those folders, and the
   torrent and its data are removed from qBittorrent. Torrents that contain
   blocked files (exe, archives, iso…) or no video are removed and
   blocklisted as soon as their file list is known; torrents stalled for 3
   checks (5 min apart) or that fail to import 3 times are replaced.
6. Every few hours (configurable) everything with auto-download on that
   is missing is searched again. In between, every 30 minutes, seer reads the newest releases
   of each indexer that has such a list (not LimeTorrents) in one or two requests and
   takes what is missing. Jellyfin is read on start and every 6 hours to mark what
   you already have. Files it has that seer didn't download are listed too, so
   you can delete or move them and add subtitles, but seer never replaces them or
   fetches subtitles for them by itself.

While nothing is found the title page says so, with how many releases there were,
why seer took none of them and when it searches again. The library shows it as
**Not found yet**.

**Pick download** on a movie, season or episode shows what the indexers have, the
best match first, with a link to its page on the site. What doesn't fit your
settings is listed below it with the reason, and you can download any of them.
Results show up as each site answers, and a line on top says which ones are
still searching. Automatic downloads wait for all of them. A proxy in front of
seer must not buffer `/api/media/*/releases` and `/api/files/*/subtitles/*`; nginx is told so by seer.

A release is recognised by the title, the original title and the other titles
TMDB has for English-speaking countries and the country it is from, such as a
Korean title in Latin letters. seer doesn't search with those other titles, but
offers them under the search field, and as buttons when nothing fits. A movie
without a year in its name isn't picked automatically.

## Running

```sh
docker run -p 8484:8484 -v ./seer:/config -v /data:/data -e SEER_AUTH_PASSWORD=secret ghcr.io/hjsielcken/seer:latest
```

Every merge to main publishes a new `latest` image (amd64), also tagged with
its commit as `sha-<commit>`. To build it yourself: `docker build -t seer .`

See `docker-compose.example.yml`; update with
`docker compose pull && docker compose up -d`. Then open http://localhost:8484, go to
Settings and fill in TMDB, qBittorrent and Jellyfin.

### Where things are stored

| In the container | What |
|---|---|
| `/config` | seer's database, settings and the key for notifications (`vapid.pem`), no media |
| `/data/torrents/Movies`, `/data/torrents/Series` | Downloads, written by qBittorrent |
| `/data/Movies`, `/data/Series` | Your library, read by Jellyfin |

Mount the one folder that holds all of these as `/data`, in seer and in
qBittorrent. Imports are then hardlinks: instant and without extra space. With
separate mounts for downloads and library, seer copies the files instead.

The folders can be changed in Settings: the download folders under qBittorrent,
the library folders under Library and import. If qBittorrent or Jellyfin see
the files under another path, set that under Library and import too. **Test
folders** there checks that seer can reach and write to them.

### Moving from Sonarr and Radarr

Settings → **Sonarr and Radarr** does a one-time import. Enter the URL and API
key of either or both; seer only reads from them (v3 API) and does not store
the keys. You first see what was found and confirm before anything is added:

- **Monitored** series, seasons, episodes and movies: seer calls this
  auto-download. What is missing or not out yet becomes a request, and seer starts searching for what is missing.
  Stop Sonarr and Radarr first, or both download the same titles.
- **Quality**: each profile becomes a list of resolutions, which you can change
  in the preview. It is stored per title and can be changed on the title's page.
  Size limits and words still come from Settings → Quality.
- **Blocklist**: by release name, and by torrent hash when their history still
  has it.
- **Files**: found at the same path, or below seer's library folder when
  Sonarr or Radarr has its root folder mounted elsewhere. Files that seer can't
  find still count as present, so nothing is downloaded again.

Running it again adds nothing twice.

### 1337x, RuTracker and FlareSolverr

Both are off until you turn them on under Settings → **Indexers**.

- Both are behind Cloudflare's check, which only a real browser passes.
  [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr) is one, in a
  container of its own: see `docker-compose.example.yml`, and fill in its URL
  under Settings → Indexers. Byparr has the same API and works too.
- **RuTracker** also needs a free account. When it wants a captcha, sign in there once with your
  browser from the same network, and save the settings in seer again. Its names
  are rewritten to what releases are usually called, such as
  `Breaking Bad S01 2008 BDRip 1080p MULTi RUSSIAN`. What doesn't say that it has
  the original sound counts as Russian.
- seer tries each page itself first, with the cookies FlareSolverr got the last
  time. Only when Cloudflare stops that does it ask FlareSolverr, which takes 10
  to 30 seconds. LimeTorrents goes this way too.
- The magnet link is on the page of each release on these two sites. seer reads
  it once it wants to download that release.

### Languages, better versions and disk space

- **Accepted languages** (Settings → Quality): the original language of a title,
  English and multi by default. A release that says it is dubbed in another
  language is rejected, with the reason in Pick download. Most releases name
  no language, and those are accepted.
- **Better versions** (Settings → Quality, off by default): replaces a file when
  a better release appears, until it has the quality you choose. Better means a
  higher resolution on your list, then a better source, then a proper or repack
  of the same release. The old file is only replaced once the new one is
  imported. Turning it on also counts for what you already have, so it can
  download a lot over time.
- **Pick download** on a title's page, a season or an episode asks what to do when there is a file already: replace it, or
  keep both. With several versions of a movie seer names them the way Jellyfin
  groups them, such as `Heat (1995) - WEBDL-1080p.mkv`, also the one that was
  there.
- **Keep free on the disk** (Settings → Library and import, 10 GB): a download
  that would go below it waits, and starts once there is space. System and the
  history say so.
- **Subtitles** that seer picked itself are replaced when a clearly better match
  appears in the first two weeks. Files you added, chose or changed, and tracks
  inside the video, are left alone.

### Downloads per series

**Downloads** puts the downloads of one series together, by season, once there
are two or more, or a season pack: open its season to see how far each episode is.
Cancel an episode, a season or the whole series there. seer then
either leaves those episodes alone (their auto-download goes off, the rest of the
series stays as it is) or blocks these releases and looks for others. A season
pack is one download, so its episodes can only be cancelled together.

Under the downloads, **History** has everything that happened, a row per title for
each day. Open a title and then a step to see the release, its files in the library
and the technical details. When a download failed and seer can't replace it, the
title is on top under **Needs attention**, until something else comes in or you
dismiss it.

### Blocked releases

Downloads → **Blocked downloads** lists what failed or was turned down, by title and
with the reason. seer skips these until you unblock them, one at a time or all of
a title.

### When something breaks

seer can send a message when an indexer, qBittorrent or Jellyfin has not worked
for a while or the disk is nearly full, and another when it works again. People
who manage settings turn on **Something breaks** for their emails under their own
account; for a webhook, tick it under Settings → Webhooks. A webhook without any
event ticked gets everything, so this too.

### Backup and restore

Settings → General → **Download a backup** (administrators only) gives a zip with a consistent copy of
seer's database: settings, library, requests, users and history. It holds your
passwords and API keys as plain text, so keep it somewhere safe. **Restore a
backup** checks the file, replaces everything and restarts seer; everyone signs in
again. What was there before stays in the data folder as
`seer.db.before-restore`. Media files are not part of it.
### Claude

seer has an MCP server, so [Claude](https://claude.ai) can use it: to find out
why something did or didn't download, and to find, add and download titles.

1. Turn on **Let Claude use seer** under Settings → Claude. It is off by default.
2. In Claude, open Settings → Connectors and add a custom connector with
   `https://<your seer>/mcp`. claude.ai has to reach seer over https, from the
   internet. For Claude Code: `claude mcp add --transport http seer https://<your seer>/mcp`.
3. Sign in with your seer account on the page that opens. Only administrators
   can connect it.

What it can do:

- **Look**: status, logs, history, settings, library, downloads, torrents and
  their files, requests, blocked releases, the files Jellyfin has for a title
  and whether seer can reach them, the library folders, and anything TMDB knows.
- **Explain**: what each indexer answered, how long it took (also in
  FlareSolverr), how fast each was over the last 1000 searches, and why seer picks or rejects a release for a title.
- **Find**: popular, new, coming, recommended and related titles.
- **Do**: add titles, search again, start one of the downloads found, cancel
  downloads, and switch auto-download. The only way it can
  remove a file from the library is by replacing it with a download you picked for that.

In Claude's apps the answers come as posters, a list of downloads to pick from,
running downloads, a timeline and more, with buttons that do these things.

Passwords, API keys, cookies, magnet links and the like are taken out of
everything it says, also out of log lines. Settings → Claude shows what is
connected, and disconnects it. Someone who is no longer an administrator is out
at once. A backup doesn't have the connections. Sign-in is OAuth 2.1 with PKCE;
only claude.ai, claude.com and apps on your own computer can connect.

**Claude says it can't connect?** Open
`https://<your seer>/.well-known/oauth-protected-resource/mcp` in a browser.

- "seer isn't open to Claude": turn it on in Settings.
- seer's own page: this seer is older than the MCP server. Update it.
- A line with `"resource":"https://<your seer>/mcp"`: seer is ready. If it says
  `http://`, or another address, set the Public URL in Settings → General.
- If that is right, the log shows `mcp: turned away` when Claude tries. Nothing
  there means that something in front of seer stops Claude, such as Cloudflare's
  bot protection or an access list. Let
  [Anthropic's addresses](https://platform.claude.com/docs/en/api/ip-addresses)
  (`160.79.104.0/21`) through.

### Playing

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

#### On a TV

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

### Problems, requests and collections

- **Report a problem** on a title's page tells the people who manage the library
  about wrong audio, bad subtitles or a broken video, for one episode or the
  whole title. They answer or solve it under **Problems**. The person who
  reported it sees the answer there, and gets a message if they left that ticked.
- **Declining a request** can come with a reason. The person who asked sees it
  under Requests and in the message about it.
- A movie shows the **collection** it belongs to, with what you have. **Request
  missing** asks for the rest, under the usual limits and approval. People who
  manage the library can **follow** a collection: films that aren't out yet, and
  new ones as they are announced, are then added by themselves (checked every 12
  hours).

### Clean up

**Clean up** lists titles that everyone who started them has watched, at least 30
days ago, and titles that nobody watched in a year, with their size. It goes by
what Jellyfin knows of each person. It only suggests: **Manage files** is where
you delete, and **Keep** takes a title off the list.

### seer as an app, with notifications

Install seer from the browser's menu (on an iPhone or iPad: Share → Add to Home
Screen). Each person can then turn on notifications for that device on their
profile page; it gets the same events they chose there for messages.

- Browsers only allow this over https, and on an iPhone or iPad only for the
  installed app.
- seer sends them through the push service of the browser's maker, encrypted so
  that only the device can read them. It needs to reach the internet for that,
  on port 443.
- The key for this is made on the first start and kept as `vapid.pem` next to the
  database. Without that file every device has to turn notifications on again.

### Deleting files

**Manage files** on a movie or series page deletes files from disk: a movie, a
whole series, seasons or single episodes. seer shows the files with their sizes
and asks before it deletes anything, because it can't be undone.

- Subtitles named after a video go with it, and folders without videos are
  cleaned up.
- Auto-download is turned off for deleted episodes and movies, so they are not
  downloaded again.
- A torrent that is still in qBittorrent holds the same data, so it is removed
  too, unless it also holds files you keep.
- With everything selected, the title can be removed from seer as well.

The ⓘ button of a file shows what is in it: the video codec, picture size, HDR,
bit rate, and every sound and subtitle track. seer reads this from Jellyfin, so a
new file has it once Jellyfin has scanned it.

**Remove** only takes a title out of seer and leaves its files alone.

### Moving a wrong download

A download that turns out to be another movie, series or episode can be moved to
where it belongs: **Manage files** → **Move…** for files in the library, or the ⋯
menu of a download in **Downloads** while it still runs. A title that isn't in the
library yet is added, with auto-download off.

- For a series you pick the episode. seer matches the files of a season pack by the
  numbers in their names, and you can correct each one or leave it out.
- When the title or episode has a file already, you choose to replace it or to
  keep both.
- Subtitles that came with the file or that you added move along. Those seer found
  for the wrong title are deleted, and it looks for new ones.
- The release is blocked for the title it came from only. **Search again** looks for
  another one right away; switched off, auto-download goes off for it.
- Torrents in qBittorrent stay as they are.

### Managing subtitles

Under a title's Files, each file shows which of your languages it has subtitles
in. The **Subtitles** button lists all of them, in any language: the tracks inside
the video and every `.srt` that belongs to it, whether named after the video
(`<video>.en.srt`, `<video>.2_English.srt`, `<video>.srt`) or left in a `Subs`
folder. Languages that aren't in Settings are folded away. There you can open one, take out the hearing-impaired tags, delete a
separate file, or add your own `.srt`.

- A language can have several files. The first is `<video>.en.srt`; the next
  says where it is from, like `<video>.Cleaned.en.srt`,
  `<video>.SubVault.en.srt` or `<video>.Added.en.srt`, and Jellyfin shows that
  word.
- Once the last subtitle in one of your languages is deleted, seer looks for
  another within a day. **Delete and block** keeps it from downloading the
  same one again, for any file and from any site. **Manage** lists what is
  blocked for a movie or episode, to unblock it; choosing it yourself
  under Search does that too.
- When a download is imported, English and your languages come along from its
  `Subs` folder, for season packs too.

### Finding subtitles by hand

**Search** in that dialog searches in any language, not only the
ones in Settings, and adds the one you choose next to the video. A file that
is already there is never replaced. It works like Pick download: the best match
is on top, and results show up as each site answers. What may be for another
movie or episode, is machine translated or is blocked stands apart.

The magnifier searches with your own words. Only OpenSubtitles really searches
with them; YIFY Subtitles and SubVault have a list per movie or episode, and the
words leave out what doesn't have them. A subtitle with only the lines in another
language says **Forced**, and seer never picks one by itself.

### Hearing-impaired subtitles

A subtitle for the hearing-impaired says **HI** under Manage. seer
looks at the text for this, so it also works for tracks that aren't marked.
Opening it shows the sounds, names of speakers and song lyrics in it
struck out, with what is left. **Remove HI tags** puts that in place of the
file, or in a file next to the video for a track inside it;
**Restore original** goes back. Untick a line to keep it as it is.

- Round brackets in the middle of a sentence stay, as in "He's not even (an
  ethnic) Sherpa." Those at the start or end of a line or between sentences are
  taken out, and so is everything in square brackets.
- For a track inside the video, the video itself is not changed. Players such as
  Jellyfin prefer the file next to it.
- Pictures (PGS, VobSub) and styled subtitles (ASS) can't be cleaned.
- Only downloads that their site marks as hearing-impaired are cleaned by
  themselves, and only while **No hearing-impaired (HI) tags**
  is on. Their original is kept too.

`go run ./dev/subscan /data/Movies /data/Series` tries the rules on a whole
library without changing anything.

### Environment

| Variable | Default | |
|---|---|---|
| `SEER_LISTEN` | `:8484` | |
| `SEER_DATA_DIR` | `/config` | SQLite database lives here |
| `SEER_AUTH_USER` / `SEER_AUTH_PASSWORD` | `admin` / empty | Local admin account, next to signing in with Jellyfin. Without this password and without a Jellyfin URL, anyone who can reach seer can use it |
| `SEER_TRUSTED_PROXY` | empty | Address or range of the reverse proxy in front, comma separated. Its `X-Forwarded-For` then says who the visitor is. Without it, 10 wrong passwords from one visitor lock out everyone behind the proxy for 15 minutes |
| `SEER_PUBLIC_URL` | empty | How people reach seer, such as `https://seer.example.com`, for the links in emails and webhooks. First start only; later under Settings → General |
| `SEER_TMDB_API_KEY`, `SEER_QBIT_*`, `SEER_JELLYFIN_*` | | Fill in the settings on the first start |
| `SEER_MOVIES_SAVE_PATH`, `SEER_TV_SAVE_PATH` | empty | Download folders, first start only. Empty uses the folder of the qBittorrent category |
| `SEER_MOVIES_LIBRARY`, `SEER_TV_LIBRARY` | `/data/Movies`, `/data/Series` | Library folders, first start only |
| `SEER_JELLYFIN_MAP_FROM`, `SEER_JELLYFIN_MAP_TO` | `/data`, `/media` | Where Jellyfin sees seer's `/data`, first start only |
| `SEER_CHROMECASTS` | empty | Addresses of TVs that seer doesn't find by itself, comma separated, first start only |
| `SEER_CAST_URL` | empty | Where the TVs in `SEER_CHROMECASTS` reach seer; other TVs use the public URL. Such as `http://192.168.1.10:8484`, first start only |
| `SEER_DEBUG` | | Verbose logs, with every API call |

To block password guessing at Cloudflare with fail2ban, see
[deploy/fail2ban](deploy/fail2ban/README.md).

### Web UI

- **Ctrl+K** searches your library and TMDB, **Ctrl+Shift+K** opens the
  commands (pages, actions, settings and whatever the open page can do). Use
  Cmd on a Mac. Typing `>` in search also switches to commands.
- Search lists what you have first, then everything else on TMDB.
- Before you type, search recommends titles you don't have yet, based on your
  latest requests and the newest titles in the library.
- Light and dark theme, following the device unless you pick one. With the
  Dark Reader extension on, seer shows its own dark theme and asks Dark Reader
  to leave the page alone. When you pick the light theme, it stays light.

## Development

```sh
cd web && npm install && npm run build   # or `npm run dev` (proxies /api to :8484)
cd .. && SEER_DATA_DIR=./data go run ./cmd/seer
go test ./...
```

Layout: `cmd/seer` (main), `internal/core` (requests, search, grab, poll),
`internal/release` (name parsing + scoring), `internal/indexer`,
`internal/qbit`, `internal/arr` (reads Sonarr and Radarr), `internal/tmdb`, `internal/jellyfin`, `internal/store`
(SQLite), `internal/webpush` (notifications to browsers), `internal/play` (playing in the browser and on a TV), `internal/cast` (finds and steers Chromecasts), `internal/api` (HTTP), `internal/mcp` (the MCP server, its sign-in and the components it shows, in `ui/`), `web/` (Preact UI, embedded in the binary).
