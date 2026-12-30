# Installing seer

How to run seer, where it keeps things, and every environment variable.

## Running

[`docker-compose.yml`](../docker-compose.yml) runs seer with Jellyfin, qBittorrent and
FlareSolverr. Put [`.env.example`](../.env.example) next to it as `.env` and fill in three things:

| In `.env` | |
|---|---|
| `SEER_SETUP_PASSWORD` | The password of your account, `admin` unless you change `SEER_SETUP_USER` |
| `SEER_TMDB_API_KEY` | From [TMDB](https://www.themoviedb.org/settings/api), free |
| `DATA_DIR` | The folder for your library and the downloads. If it isn't owned by user 1000, set `PUID` and `PGID` too |

`docker compose up -d` then does the rest, on the first start only:

- `setup` makes the folders and gives qBittorrent your account.
- seer makes the same account in Jellyfin, with the libraries Movies and Series, and
  gets itself an API key.

After about half a minute you can sign in to seer (port 8484), Jellyfin (8096) and
qBittorrent (8888) with that account. It is an account of Jellyfin, so other people get one
there too. Changing `.env` later doesn't change the password: do that in Jellyfin and
qBittorrent, and give seer the new one of qBittorrent under Settings.

Update with `docker compose pull && docker compose up -d`. Every merge to main that changes
the server or the web app publishes a new `latest` image (amd64), also tagged with its
commit as `sha-<commit>`. A [release](https://github.com/HJSielcken/seer/releases) also has
its version as a tag, such as `0.1.0`, to stay on it. To build it yourself:
`docker build -t seer .`

### With your own Jellyfin or qBittorrent

Remove their services from `docker-compose.yml` and say in `.env` where they are, before
the first start:

```sh
SEER_JELLYFIN_URL=http://192.168.1.10:8096
SEER_JELLYFIN_API_KEY=...        # Jellyfin → Dashboard → API Keys
SEER_QBIT_URL=http://192.168.1.10:8080
SEER_QBIT_USERNAME=...
SEER_QBIT_PASSWORD=...
```

Mount the same folder as `/data` in them, or see [below](#where-things-are-stored). To move
them into this file instead, copy what they have under `/config` to `./config/jellyfin` and
`./config/qbittorrent` first: `setup` leaves it alone.

### If seer runs already

Your settings are in seer's database, and your own `docker-compose.yml` keeps working. To change to
this one, stop the containers and move seer's folder to `./config/seer`. What is filled in in `.env` goes
before what you saved in seer, and this file fills in the addresses of Jellyfin and FlareSolverr too: give
your own in `.env` if they are elsewhere.

### Chromecasts

seer can't find Chromecasts from inside Docker's network. Fill in their addresses as
`SEER_CHROMECASTS`, or under Settings → Playing. With `network_mode: host` instead of
`ports`, seer finds them by itself, but the other containers have no names then: use the
address of the server for them, and open port 8191 of FlareSolverr.

### A port for streams

[Streaming a torrent](playing.md#streaming-a-torrent) works without one, as seer connects to
others itself. With an open port others can connect to seer too, which helps when few people have
a torrent. Fill in a port under Settings → Playing → Memory, speed and connections, such as 6882, add
`"6882:6882/tcp"` and `"6882:6882/udp"` to the `ports` of seer, and forward it in your router. Take
another one than qBittorrent has.

### The graphics chip

A torrent you stream that your device can't show gets another picture while it comes in. The graphics chip of an
Intel or AMD processor does that many times faster than the processor itself. In `docker-compose.yml`, remove the `#` before
`devices` and `group_add` of seer, and fill in the number that `getent group render` gives on your server. System in seer has a
line **Graphics chip**, which says whether it works, or why not. Everything it takes is in the image.

### Updates

The server asks GitHub every six hours for the latest release. System says when it is
older. Once the server is up to date, an older Android app offers the new APK on Home, and
an LG TV that has seer open asks to load the new version.

## Where things are stored

| On the server | In the containers | What |
|---|---|---|
| `./config/seer` | `/config` | seer's database, settings and the key for notifications (`vapid.pem`), no media |
| `DATA_DIR/torrents` | `/data/torrents` | Downloads, written by qBittorrent |
| `DATA_DIR/Movies`, `DATA_DIR/Series` | `/data/Movies`, `/data/Series` | Your library, read by Jellyfin |

seer, qBittorrent and Jellyfin all see that one folder as `/data`, so there are no paths to
fill in. Imports are hardlinks: instant and without extra space. With separate mounts for
downloads and library, seer copies the files instead.

The folders can be changed in Settings: the download folders under qBittorrent,
the library folders under Library and import. If qBittorrent or Jellyfin see
the files under another path, set that under Library and import too. **Test
folders** there checks that seer can reach and write to them.

## Moving from Sonarr and Radarr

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

## Backup and restore

Settings → General → **Download a backup** (administrators only) gives a zip with a consistent copy of
seer's database: settings, library, requests, users and history. It holds your
passwords and API keys as plain text, so keep it somewhere safe. **Restore a
backup** checks the file, replaces everything and restarts seer; everyone signs in
again. What was there before stays in the data folder as
`seer.db.before-restore`. Media files are not part of it.

## Environment variables

What you fill in here decides that setting: Settings shows it, with the name of the variable, and doesn't let you
change it. To change it, edit `.env` and run `docker compose up -d`. Remove the variable to change it in seer
again. A list, such as `SEER_CHROMECASTS`, `SEER_MOVIE_RESOLUTIONS`, `SEER_TV_RESOLUTIONS` or `SEER_SUBTITLE_LANGUAGES`,
has both what is in the variable and what you add in Settings, each once. `SEER_SETUP_*` only fills in the account
of qBittorrent on the first start.

| Variable | Default | |
|---|---|---|
| `SEER_SETUP_USER`, `SEER_SETUP_PASSWORD` | `admin` / empty | The account for a new Jellyfin and qBittorrent, see [Running](#running). Empty sets up nothing |
| `SEER_LISTEN` | `:8484` | |
| `SEER_DATA_DIR` | `/config` | SQLite database lives here |
| `SEER_AUTH_USER` / `SEER_AUTH_PASSWORD` | `admin` / empty | Local admin account, next to signing in with Jellyfin. Without this password and without a Jellyfin URL, anyone who can reach seer can use it |
| `SEER_TRUSTED_PROXY` | empty | Address or range of the reverse proxy in front, comma separated. Its `X-Forwarded-For` then says who the visitor is. Without it, 10 wrong passwords from one visitor lock out everyone behind the proxy for 15 minutes |
| `SEER_PUBLIC_URL` | empty | How people reach seer, such as `https://seer.example.com`, for the links in emails and webhooks |
| `SEER_TMDB_API_KEY`, `SEER_QBIT_*`, `SEER_JELLYFIN_*` | | Where these are, and their keys. Until you say otherwise, qBittorrent's account is that of `SEER_SETUP_*` on the first start |
| `SEER_MOVIES_SAVE_PATH`, `SEER_TV_SAVE_PATH` | empty | Download folders. Empty uses the folder of the qBittorrent category |
| `SEER_MOVIES_LIBRARY`, `SEER_TV_LIBRARY` | `/data/Movies`, `/data/Series` | Library folders |
| `SEER_JELLYFIN_MAP_FROM`, `SEER_JELLYFIN_MAP_TO` | `/data`, `/data` | Where Jellyfin sees seer's `/data` |
| `SEER_CHROMECASTS` | empty | Addresses of TVs that seer doesn't find by itself, comma separated |
| `SEER_CAST_APP` | empty | App ID of [seer's own player on the TV](playing.md#seers-own-player-on-the-tv) |
| `SEER_SENTRY_DSN` | empty | Where the web app and the Android app [report errors](#error-reports). Empty reports nothing |
| `SEER_DEBUG` | | Verbose logs, with every API call |

To block password guessing at Cloudflare with fail2ban, see
[deploy/fail2ban](../deploy/fail2ban/README.md).

## Error reports

seer reports nothing by itself. To see what goes wrong in the web app and the Android
app, make a project at [Sentry](https://sentry.io) and set its DSN as
`SEER_SENTRY_DSN`. The server hands it to the browsers and phones that use it, so the
app from the releases needs nothing of its own. In Sentry the environments `web` and
`android` tell them apart.

Only errors are sent, with the pages opened and the calls made just before, without who
it was. Passwords, sign-in codes, keys and what people searched for are taken out first.
Titles and names of files can be in the text of an error. Errors of the server are not
sent; they are under **System**.
