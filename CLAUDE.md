# Notes for working on this repository

## The apps stay in sync

seer has four apps, which can do the same things: the web app (`web/`, Preact), the Android app (`app/`, Compose), the app for LG TVs and
the one for Debian and Ubuntu. The last two show the web app, so a feature of the web app has to work there too, on a TV with only the arrows, OK
and Back: don't hide it there (`onTV`), or say why. The web app and the Android app look the same on a phone. When you change one, change the other in the same pull request, or say in it why not: a screen,
a drawer, a menu and the order of its items, a button, a text, a colour, an icon, a permission, a new route of the API.

Put what both need in one place instead of writing it twice:

| What | Where |
| --- | --- |
| Texts | `core/strings/en.json`. The app gets them as `Strings` (`:core:model:generateStrings`), the web app through `web/src/strings.js` |
| Pages, their order, icons and permissions, the words for a status | `core/model`: `Pages.kt`. The web app's copy is `web/src/commands.js` |
| Order of menu items, how dates, sizes and names are written | `core/model`: `Format.kt` and the files beside it. The web app's copy is `web/src/format.js` |
| Sections of Settings and their groups, the stops of the size slider | `core/model`: `SettingsSection.kt`, `SizeRange.kt`. The web app's copies are `web/src/settings-sections.js` and `web/src/size-range.js` |
| Colours of both themes | `core/model`: `Colours.kt`, the same as the variables at the top of `web/src/style.css` |
| What subtitles can look like | `core/model`: `SubtitleLook.kt`. The web app's copy, also for the player in `web/tv`, is `web/src/subtitle-look.js`, and the server knows the names (`Look` in `internal/play`) |
| Whether better versions replace the files of a title (as in Settings, on, off) | `core/model`: `Better` in `Requests.kt`. The web app's copy is `betterChoices` in `web/src/components.jsx`, and the server keeps `media.upgrades` |
| The quality of a title, a season or an episode | The server keeps it, and `internal/core/quality.go` says what follows what: an episode its season, a season the series, the series Settings. `core/model`: `Quality` in `Requests.kt` and `seasonQuality` in `TitleState.kt`; the web app's copies are `QualityDialog` in `web/src/components.jsx` and `qualityItem` in `web/src/title.jsx` |
| What can be streamed, and how a torrent that comes in does | `core/model`: `Streaming.kt`. The web app's copies are `web/src/streaming.js` and `web/src/streams.jsx`; the server says what a device plays (`Unfit` in `internal/play/streams.go`) |
| What a device plays with ("webOS on OLED55C34LA") | `core/model`: `Devices.kt`. The web app's copy is `deviceLine` in `web/src/device.js`, and the server tells the kind and the name (`internal/play/screens.go`) |
| What is in Coming up on Home, and under which month | `core/model`: `ComingUp.kt`. The web app's copy is `web/src/coming-up.js`, which shows only cards on a wide screen, and more of them on a wider window (`useColumns`) |
| What the card at the top of a title says while nothing of it is here | `core/model`: `standing` in `TitleState.kt`. The web app's copy is `standing` in `web/src/missing-search.jsx` |
| How titles are found by what you type, also with a typo | `core/model`: `Find.kt`. The web app's copy is `web/src/find.js` (`FindTest` runs both). Commands and settings use `match` in `Format.kt` and `format.js` |
| Files of a title by folder | `core/model`: `FileTree.kt`. The web app's copy is `web/src/file-tree.js` |
| The words and states of a move to another device | `core/model`: `Moving` and `OpenScreen` in `Playing.kt`. The web app reads the answers of the server as they are (`web/src/devices.jsx`) |
| Icons | `core/model`: `SeerIcons.kt`, the same as `web/src/icons.jsx` (`SyncTest` compares every shape). What CSS draws itself, such as the arrow of a select, uses `--open`, `--check` and `--x` in `style.css` |
| Answers of the server | `core/model`: `Media.kt`, `Downloads.kt`, `People.kt`, `Files.kt`; the calls are in `core/client` |

A title opens complete, in the view it stays in: to watch what can be played, else to manage. Both apps have the pages of the
titles in view at hand for that, with their answers and the pictures at the top (`web/src/ahead.js`; the app's `ui/Ahead.kt`). What
the page of a title asks for when it opens goes in both, and in the app a new list of titles calls `LoadAhead`.

The pages of the web app are as wide as the window: grids and rows show more on a wide one. Only what you fill in (`.narrow`, `.every`) and long text stay narrow.

Not all of the web app reads `en.json` yet. Move a text there when you touch it.

The web app on a phone (760px and narrower in `style.css`) is the example for how the Android app looks: compare a
screenshot of both after a change. `./gradlew :app:recordRoborazziDebug -Pscreenshots` draws the app's screens; on a pull
request the label `screenshots` does.

## The Android app

- `core/` knows nothing of Android: Kotlin for the JVM and JavaScript.
- `app/src/main/java/nl/sielcken/seer/ui` has no Android imports: it asks the phone for things through `Platform`, whose
  one implementation is `AndroidPlatform`. It uses Compose's foundation, not Material, as the look is seer's own.
- Manage of a title looks as Watch does: a plain line for how it is doing, the description, the buttons, and Seasons, Files and History as
  sections whose rows open alike (`SectionRow` in `Parts.kt`, `SectionToggle` in `components.jsx`). The tag Ready is only in Manage.
- The files of a title are managed in the list on its page (`TitleFiles.kt`, `web/src/title-files.jsx`): what a file or folder can do is in its menu, and
  a long press selects it. The popup Manage files, where you choose files too, is only for Clean up; the list uses its question before deleting.
- Every dialog, drawer and menu is opened with `App.show`, `App.ask` or `MenuBtn`, and looks as `web/src/dialog.jsx` does on a phone.
- A settings page starts short: what is rarely needed goes in a `Fold` (both apps have one), which opens by itself for Find a setting.
- What an environment variable fills in can't be changed in Settings, and a list has what is in the variable and what was added (`internal/config/fromenv.go`,
  where a new variable goes). Both apps show that by `fromEnv` and `listsFromEnv` in `/api/settings`.
- A page asks the server with `fetch`, which also loads again after any change and only while the app is on the screen.
- Everything that starts a video goes through `App.play` (`ui/PlayOn.kt`; the web app's is `play` in `web/src/play-on.jsx`), which plays on
  the TV, phone or browser chosen with the cast button, or else on the device itself. So there is no "Play on TV" anywhere, and an LG TV has no cast button.
- A torrent that comes in (`ui/Streams.kt`, `web/src/streams.jsx`) plays through the same: `playStream` beside `play`, and `stream` in place of
  `mediaId`, `season` and `episode` in every call of `/api/play`, `/api/cast` and `/api/move`. Whoever opens one ends it (`DELETE /api/streams/<id>`) when it never played.
- A stream that a device can't play as it is gets converted by seer itself, not by Jellyfin: `planFor` in `internal/play/converting.go` changes as little as it can
  (package, sound, picture), and `internal/convert` has ffmpeg make pieces that stay in memory, with the names of the parts that Jellyfin's have. ffmpeg starts anew at every jump.
  How a release will play is `playsHow` in `Streaming.kt` and `streaming.js`. When a player can't show it after all it asks again with `redraw`, once.
- Another torrent for what plays on a device is the button `torrent` of the remote (`Player.another` in `internal/play/streams.go`), also in the player of the LG TV
  (`useTorrent` in `web/src/streams.jsx`). It opens beside the old one (`instead` in `POST /api/streams`), and seer checks that the device plays it before it stops that.
- Where somebody is in a stream is kept by seer (`internal/play/streamed.go`), one for each title with its release, as Jellyfin doesn't have the video.
  `/api/play/continue` puts it between what Jellyfin knows. Playing without a position goes on there, and position 0 is from the start.
- Subtitles of a stream are read from what has come in (`internal/stream/subtitles.go`), so one inside the video is `live`: every player reads it again now
  and then. One you find or add is only in the memory of the stream, under `/api/streams/<id>/subtitles`, and the dialogs get there with `MediaFile.base` and `baseOf`.
  Without its HI tags (`Clean`, `/api/streams/<id>/subtitle/clean`) a subtitle keeps its key and gets another address; tags go out each time it is read, so also from what comes in later.
- What plays goes on on another device through the list Devices (`ui/Devices.kt`, `web/src/devices.jsx`), in the players, the remote and behind the cast button.
  It is one list with one look everywhere: while something plays, the device you pick takes it over, and when nothing plays, Play goes there from then on.
  seer does the moving (`internal/play/move.go`, `/api/move`): the old device pauses at once, and stops when the new one says that it plays. When that
  fails it stays where it was, paused. Once it is moved the old one gets a 409 and can't save its position any more. Keep these rules.
  Phones and browsers are in the list while seer is on their screen, as they ask `/api/screens/open` all the time; a TV isn't one of those.
  A chosen phone or browser is `screen:<id>` (`ChosenTV.SCREEN`, `onScreen`), and Play starts there with a move without a `from` (`Mover.send`, `sendTo`).
- A phone or browser that plays has the same bar, remote and notification as a TV, for who is connected with it (`internal/play/steer.go`): it is in
  `/api/cast?self=<own id>` as `screen:<id>`, and its player asks `/api/play/orders/<playback>` what to do and tells how it is doing with its progress
  (`Watch.steer` in `ui/Player.kt`, the same in `web/src/player.jsx`). A new button on the remote needs an order there, in both players.
- A click outside a panel of the player closes it, also beside the buttons in the bars, and doesn't pause the video.
- The media notification is `PlayingService.kt`. It shows what `PlayingNews` (`ui/NowPlaying.kt`) tells it: the video on the phone, or
  the TV, phone or browser this person plays on or is connected with, whoever casts to it. The web app's side is `showPlaying` in `web/src/playing.js`, which
  can't show a TV.
- `app/shared.keystore` is public on purpose, so every build installs over the last one.
- The workflow is `.github/workflows/android.yml`; what it does is in `.github/scripts/android.sh`.
- The app and the server are released together, with one version, by `.github/workflows/release.yml`.
- The server finds a new release (`internal/core/update.go`, `/api/update`), and `Update.kt` in `core/model` says who sees what:
  a line under System for the server (`ui/Updating.kt`, `web/src/update.jsx`), and on the app's Home the new APK, once the server
  is updated. The web app loads a new version by itself; on an LG TV it asks first (`askForUpdates` in `version.js`).

## The app for LG TVs

`webos/` only asks for the address of seer and opens the web app there, so the TV shows the web app itself, with the class
`on-tv` on `<html>` and `onTV` (`web/src/webos.js`) in the code. What plays on a TV has a screen of its own, `web/src/tv-player.jsx`: in this app
`from-phone.jsx` plays it with LG's player, both what a phone sends and what somebody starts on the TV (`WatchOnTV`; `player.jsx` is only for when
seer can't steer the TV), and on a Chromecast `web/tv` does with Google's. It looks and works
as the player of this app: what they share is in `web/src/player-parts.jsx`, `style.css` and `webos.css`, and a change to the controls in
`player.jsx` goes in `tv-player.jsx` too.

- Everything has to work with the arrows, OK and Back alone. `arrows.js` finds the next button by where it is, so a new
  screen needs nothing, as long as what you press is a `button`, `a` or `input`. Holding OK is a long press.
- The TV has a menu and Home of its own (`tvPages` in `main.jsx`, `tv-home.jsx`): you come to watch, so the rest is under More.
- Something with a minus and a plus is a `Stepper` (`player-parts.jsx`): one stop, where left and right change it.
- A `<select>` opens as a dialog (`pick.jsx`). Nothing takes the focus into a text field by itself, as that opens the keyboard.
  The arrows stop at what is around a field (`stand` in `arrows.js`), and OK goes into it: a TV opens its keyboard for a
  read-only field too. Enter on that keyboard sends no form by itself.
- LG's own player plays the video. It doesn't send cookies, so it gets `/play/<id>` addresses (`openLink`).
- LG's player can get stuck without an error. `stuck.js` has seer log each pause and stop of both players, with the cause ("the video
  on the TV"). It never picks a simpler version. Only after somebody pressed Play or jumped it helps: a second back after a long
  pause or when nothing comes in, as a proxy drops a paused connection after a minute, and then the video loaded again, once.
- webOS 24 is Chrome 108, 25 is 120 and 26 is 132: don't use what is newer.
- What somebody started on the TV itself has `byTV` in `/api/cast`. The apps name it in the list of TVs, and show its bar and remote only to who chose that TV
  (`steers` in `play-on.jsx`, `CastState.steered`).
- The network can go away and seer can restart at any moment. `from-phone.jsx` then asks again, loads the video again only when that broke, and
  connects anew when seer forgot it. Keep it that way: only an order to stop, or a 404 while nothing was lost, ends a video.
- A TV is in the list of TVs once. seer knows an LG TV with the app and the Chromecast in it by their address (`devices` in
  `internal/play/lg.go`), and so does the phone (`CastState.with`). seer opens the app over the network (`internal/webos`) and casts when that fails.
- A stream starts on the TV as on any device: `StreamPicker` without the choice of a device, then `WatchOnTV`, which waits until the stream is ready before it
  asks seer to play it.
- What is only for a TV and its remote has no counterpart in the Android app.
- The page for a Chromecast (`web/tv`) is on GitHub Pages, one for every seer (`.github/workflows/cast.yml`), and not in the image. So a newer page
  meets an older seer, and for a moment the other way round: add to what they tell each other (`ownVideo` and `said` in `internal/play/own.go`), and don't change or remove what is in it.

## The app for Debian and Ubuntu

`desktop/` (Tauri) only asks for the address of seer and opens the web app there, as `webos/` does, so nearly every change is one of
the web app and needs no new package. `desktop` in `web/src/desktop.js` tells whether the page is in it. mpv draws under the page
(`desktop/src/player.rs`), which is see-through while it plays (`.see-through` in `style.css`), and `MpvVideo` acts as the `<video>`
of `player.jsx`: what the player uses of a `<video>` has to be there too, also its events.

- An older package opens a newer web app, and the other way round: add to `src/page.js`, and don't change or remove what is in it.
- mpv has no cookies, so it gets `/play/<id>` addresses (`openLink`), but unlike an LG TV its page is steered as a browser is (`steerable`).
- For mpv Jellyfin converts to pieces of MPEG-TS: ffmpeg can't jump in the ones of MP4.
- The page gets the commands of the window only on the address that somebody filled in, and mpv plays only `/play/` there. Keep it so.
- The package is built only when `desktop/`, its script or its workflow changes; a release takes the last one along otherwise.
- What a browser does by itself has to be made here: the full screen, and Alt+← and Alt+→ for back and forward (`desktop.js`).
- What is only for this app has no counterpart in the Android app, but its kind (`desktop`) is in `Devices.kt` too.

## Errors in Sentry

Both apps report their errors to the Sentry project in the server's `SEER_SENTRY_DSN`, which `/api/auth/me` hands them.
The image and the APK are public, so never put a DSN in the code. Only errors go out, without who it was, and
`Scrub.kt` (the web app's copy is `web/src/scrub.js`, `SyncTest` compares them) takes secrets out of the text. What the
server or the network says no to is no error of the app: `ApiError` and `Unreachable` are left out. The web app's side is
`web/src/reporting.js` and `sentry.js`, the app's `CrashReports.kt`.

## Signing in

A session is a cookie, also in the app. Besides a password there are codes that work once, for five minutes
(`internal/api/codes.go`): a QR code each way between the web app and the phone (`web/public/open.html` hands one that
the phone's own camera scanned to the app), and Jellyfin's Quick Connect. Keep codes and secrets out of the path of a call,
because paths end up in logs.
