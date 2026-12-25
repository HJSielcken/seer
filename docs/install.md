# Installing seer

How to run seer, where it keeps things, and every environment variable.

## Running

```sh
docker run -p 8484:8484 -v ./seer:/config -v /data:/data -e SEER_AUTH_PASSWORD=secret ghcr.io/hjsielcken/seer:latest
```

Every merge to main that changes the server or the web app publishes a new `latest`
image (amd64), also tagged with its commit as `sha-<commit>`. A [release](https://github.com/HJSielcken/seer/releases)
also has its version as a tag, such as `0.1.0`, to stay on it. To build it yourself: `docker build -t seer .`

See [`docker-compose.example.yml`](../docker-compose.example.yml); update with
`docker compose pull && docker compose up -d`. Then open http://localhost:8484, go to
Settings and fill in TMDB, qBittorrent and Jellyfin.

The server asks GitHub every six hours for the latest release. When it is older, those
who may manage settings see that on Home, in the web app and the Android app. Once the
server is up to date, an older Android app offers the new APK to whoever uses it.

## Where things are stored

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
| `SEER_CAST_APP` | empty | App ID of [seer's own player on the TV](playing.md#seers-own-player-on-the-tv), for while the field under Settings → Playing is empty |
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
