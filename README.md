# seer

**Ask for a movie or series, and watch it when it's there. One app for your whole
media server.**

seer finds, downloads and sorts movies and series, gets the subtitles, and plays
them in your browser or on your TV. It is one small container next to Jellyfin and
qBittorrent, in the place of Sonarr, Radarr, Prowlarr, Bazarr and Jellyseerr.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/home-dark.webp">
  <img alt="Home: go on watching, and what is coming up" src="docs/images/home-light.webp">
</picture>

[Quick start](#quick-start) · [Documentation](#documentation)

## Watch

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/title-dark.webp">
  <img alt="A series, with Resume as the first button" src="docs/images/title-light.webp">
</picture>

- **Go on where you were.** Home starts with what you were watching. Your place and
  what you have seen are kept in your own Jellyfin account.
- **In every browser.** Jellyfin converts only what your screen can't play. Playback
  details tell what is converted, and why.
- **On your TV.** Cast to a Chromecast or a TV with Google Cast, also from Firefox
  and Safari, because seer talks to the TV itself. Every page then has a remote.
- **Without waiting for a download.** [Stream](docs/playing.md#streaming-a-torrent) a torrent
  of a movie or an episode you don't have, in the browser, the app or on a Chromecast.
- **On an LG TV**, seer also has an [app](#the-app-for-an-lg-tv) that you
  use with the TV's own remote.
- **Subtitles you can read.** Choose their size and how high they stand, and move them
  in time when they don't match. They never hang halfway in a black bar.

![The player, with the size and height of the subtitles](docs/images/player.webp)

## Ask for it, and it comes

- **Request** a movie, a whole series or a few seasons. Approve requests yourself, or
  let them through by themselves, with a limit per week if you like.
- **The best release that fits.** You choose the resolutions, sizes and languages.
  seer searches your indexers, prefers season packs, and looks for another release
  when a download stalls or turns out to be wrong.
- **Pick one yourself** whenever you want. What doesn't fit your settings is listed
  too, with the reason.
- **New episodes** come in by themselves, and so do better versions if you want them.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/pick-dark.webp">
  <img alt="Pick download: the best match on top, the others below it" src="docs/images/pick-light.webp">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/downloads-dark.webp">
  <img alt="Downloads, with the time each one is ready" src="docs/images/downloads-light.webp">
</picture>

## A library that looks after itself

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/library-dark.webp">
  <img alt="The library, with a poster for every title" src="docs/images/library-light.webp">
</picture>

- **Sorted for Jellyfin**, with hardlinks: at once, and without extra disk space.
- **Subtitles** in your languages from the video itself or from the internet, with the
  tags for the hearing-impaired taken out if you want.
- **Clean up** lists what everybody has watched or nobody looks at. You decide what goes.
- **For the whole household.** People sign in with their Jellyfin account and get only
  the permissions you give them. They can report a problem with a title, and get a
  message when theirs is ready.
- **Ask Claude.** With the built-in MCP server, [Claude](docs/claude.md) can find
  titles, start downloads and explain why something didn't come.

## The Android app

<p>
  <img alt="Home in the app" src="docs/images/app-home.webp" width="24%">
  <img alt="A movie in the app" src="docs/images/app-title.webp" width="24%">
  <img alt="The library in the app" src="docs/images/app-library.webp" width="24%">
  <img alt="The remote of a TV in the app" src="docs/images/app-remote.webp" width="24%">
</p>

Everything the web app does, on your phone: watch, cast, request and manage. Get the
APK from the [releases](https://github.com/HJSielcken/seer/releases), and sign in by
scanning the QR code under My settings, Connect your phone. `debug-latest` there is
the newest build of `main`: it is called "seer debug" and installs beside a numbered
release.

![The player in the app](docs/images/app-player.webp)

## The app for an LG TV

![Home on an LG TV, with what you were watching first](docs/images/tv-home.webp)

seer as a TV app, for the arrows, OK and Back of the TV's own remote. It plays with LG's
player: the original file, with HDR, Dolby Vision and Dolby sound where the TV has them.
It needs webOS 24 or newer. LG's store doesn't have it, so you
[put it on the TV yourself](docs/playing.md#the-app-for-an-lg-tv), once.

<p>
  <img alt="A series on an LG TV, with Resume as the first button" src="docs/images/tv-title.webp" width="49%">
  <img alt="The player on an LG TV" src="docs/images/tv-player.webp" width="49%">
</p>

## The app for Debian and Ubuntu

seer in a window of its own, for a laptop or computer with Linux. mpv plays the videos: the
original file with any sound and any subtitles, so nothing has to be converted as for a
browser. It needs Ubuntu 24.04 or Debian 13, or newer. Get the `.deb` from the
[releases](https://github.com/HJSielcken/seer/releases) and
[install it](docs/playing.md#the-app-for-debian-and-ubuntu), once.

## Quick start

You need Docker and a free [TMDB API key](https://www.themoviedb.org/settings/api).
[Jellyfin](https://jellyfin.org) and [qBittorrent](https://www.qbittorrent.org) come along,
connected to seer already. seer downloads torrents only, and its image is for amd64.

```sh
mkdir seer && cd seer
curl -O https://raw.githubusercontent.com/HJSielcken/seer/main/docker-compose.yml
curl -o .env https://raw.githubusercontent.com/HJSielcken/seer/main/.env.example
# Choose a password in .env, and fill in your TMDB key and the folder for your media. Then:
docker compose up -d
```

Open `http://<your server>:8484` after half a minute and sign in with the account from
`.env`. Do you have Jellyfin or qBittorrent already? Then
[keep them](docs/install.md#with-your-own-jellyfin-or-qbittorrent). Coming from Sonarr and Radarr? seer
[takes over](docs/install.md#moving-from-sonarr-and-radarr) your titles, quality and
blocklist.

To watch, people need the permission **Watch**, and **Play on TV** for a TV. For TVs, see
[On a TV](docs/playing.md#on-a-tv).

## Documentation

| | |
|---|---|
| [Installing](docs/install.md) | Docker Compose, folders, environment variables, backup, moving from Sonarr and Radarr |
| [Searching and downloading](docs/downloads.md) | How seer chooses, indexers, FlareSolverr, wrong downloads, cleaning up |
| [Playing](docs/playing.md) | The player and its keys, TVs, networks and proxies |
| [Subtitles](docs/subtitles.md) | Finding, managing and cleaning them |
| [Requests, problems and notifications](docs/people.md) | For everyone who uses seer |
| [Claude](docs/claude.md) | Connecting Claude, and what it can do |
| [Development](docs/development.md) | Building seer, and where things are in the code |

The pictures show made-up titles.
