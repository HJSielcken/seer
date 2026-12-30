# Development

```sh
cd web && npm install && npm run build   # or `npm run dev` (proxies /api to :8484)
cd .. && SEER_DATA_DIR=./data go run ./cmd/seer
go test ./...
```

[`dev/`](../dev/README.md) runs it with a Jellyfin and qBittorrent of its own.

Layout: `cmd/seer` (main), `internal/core` (requests, search, grab, poll),
`internal/release` (name parsing + scoring), `internal/indexer`,
`internal/qbit`, `internal/arr` (reads Sonarr and Radarr), `internal/tmdb`, `internal/jellyfin`, `internal/store`
(SQLite), `internal/webpush` (notifications to browsers), `internal/play` (playing in the browser and on a TV), `internal/stream` (plays a torrent while it comes in, with parts of it in memory and nothing on disk), `internal/convert` (makes HLS of that for what can't play it, with ffmpeg on the graphics chip or the processor; needs ffmpeg for its tests), `internal/cast` (finds and steers Chromecasts), `internal/webos` (opens the app on an LG TV and sets its volume), `internal/videocheck` (looks for damage in video files, with ffmpeg from the image; for its tests and for running seer without Docker, install ffmpeg), `internal/setup` (`seer setup`: the folders and qBittorrent's first configuration), `internal/api` (HTTP), `internal/mcp` (the MCP server, its sign-in and the components it shows, in `ui/`), `web/` (Preact UI, embedded in the binary).

## The Android app

The app is in `app/`, on Kotlin that knows nothing of Android in `core/`: the
texts (`core/strings/en.json`, which the web app reads too), the order of pages
and menus, how things are written, and the client of the API.

`./gradlew :app:assembleDebug` builds it with the Android SDK, and
`./gradlew :app:recordRoborazziDebug -Pscreenshots` draws every screen. A pull
request gets a debug APK in a comment, and the screenshots with the label
`screenshots`. A merge to `main` updates the `debug-latest` release. `CLAUDE.md` says how the web app and the app stay in sync.

## The app for an LG TV

`webos/` is a small app that asks where seer is and opens the web app there. So nearly
everything about the TV is in the web app, and only runs on a TV: `web/src/webos.js`
(the TV and its player), `tv-home.jsx` (its Home), `arrows.js` (the remote), `webos.css` (sizes) and `pick.jsx`
(choosing from a list). `from-phone.jsx` plays what somebody sends to the TV and what somebody starts there; the server's side is
`internal/play/lg.go`. Only when seer can't steer the TV, `player.jsx` plays there. How that looks is in `tv-player.jsx`, which the player for Chromecasts (`web/tv`) uses too.

`cd web && npm ci && cd .. && node webos/build.mjs 0.2.0` makes
`out/nl.sielcken.seer_0.2.0_all.ipk`. The **LG TV**
workflow does the same on a pull request that changes `webos/`. To look at it without a TV, open the web app in
Chrome in a window of 1920 by 1080, with a user agent that contains `Web0S`: the arrow
keys and Enter are the remote then.

LG's [simulator](https://webostv.developer.lge.com/develop/tools/simulator-installation) runs the
app itself, with a remote and the TV's keyboard: `ares-launch -s 26 <folder>`, with the folder that
is in the `.ipk` under `usr/palm/applications`. Press the keys of its keyboard with the arrows of its
remote: after a click on one the page has lost the focus. It can't show how a real TV plays MKV, HDR or Dolby.

## The app for Debian and Ubuntu

`desktop/` is a small [Tauri](https://tauri.app) app: a window that asks where seer is (`start/`) and opens the
web app there, with mpv under the page (`src/player.rs`). The page is see-through while a video plays, so
the player is that of the web app. `web/src/desktop.js` steers mpv as if it were a `<video>`.

With Rust, `libwebkit2gtk-4.1-dev` and `libmpv-dev`, `cargo run` in `desktop/` starts it, and
`VERSION=0.0.1 .github/scripts/desktop.sh build` puts the package in `out/`. The **Desktop**
workflow does the same on a pull request that changes `desktop/`. A release takes the package of the
last one when nothing in `desktop/` changed. Without a graphics card, as in a virtual machine, mpv
draws in a simpler way.

In a debug build with `SEER_STDIN=1` every line you type runs as JavaScript in the page, for tests.

## The player for Chromecasts

`web/tv` is a page that a Chromecast opens. The **Chromecast player** workflow puts it on GitHub Pages
after a merge to `main`, so it is one page for every seer, whatever its version. `npm run build:tv` in `web/`
builds it in `web/dist-tv`. Google starts it by an app ID, which the build of the image
takes from the variable `CAST_APP_ID` in GitHub. It is no secret. A build without it, such as one of your own, uses
Google's player.

To have one of your own in a fork:

1. Settings → Pages → Source: **GitHub Actions**.
2. In the [Google Cast SDK Developer Console](https://cast.google.com/publish), which costs $5 once, add an
   application of the type **Custom Receiver** with the address of that page, such as `https://<you>.github.io/seer/`.
3. Settings → Secrets and variables → Actions → Variables: add `CAST_APP_ID` with the application ID. Then run
   the workflows **Chromecast player** and **Test and publish** by hand.

Until you publish the application, it opens only on TVs whose serial number you add in the same
console. That takes about 15 minutes; then restart the TV. While it isn't published, Chrome and
the Android app find only those TVs by themselves. For an image you build yourself there is `--build-arg CAST_APP_ID=…`.

## Updates of packages

Every Monday Dependabot (`.github/dependabot.yml`) opens one pull request with the new versions of all packages:
Go, npm, Gradle, Cargo and the Docker images, once those are three days old. When its tests pass, the **Dependencies** workflow merges it and starts the
workflows on `main`, which publish the image and the debug APK. When something fails it stays open: push a fix to
its branch, and it is merged after all.

Update these by hand: the actions in `.github/workflows`, and what has its version in a script or an address
(ffmpeg in the `Dockerfile`, Tauri's tool in `.github/scripts/desktop.sh`).

## Releasing

Run the **Release** workflow by hand on `main` with a version, such as `0.2.0`. It
tests and builds the Docker image and the app (which R8 makes smaller and faster) and the packages for LG TVs
and Debian, and then makes the tag `v0.2.0` and one release with all of them. Don't make a tag or a
release by hand: nothing is built for it.
