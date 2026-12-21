# seer

A lightweight, single-container replacement for Sonarr, Radarr, Jellyseerr,
Prowlarr and (soon) Bazarr. Go backend, Preact UI, SQLite, qBittorrent,
Jellyfin. Torrents only.

## Status

| Phase | What | State |
|---|---|---|
| 1 | Go server, SQLite schema, settings, TMDB client | done |
| 2 | Discover/search, request movies or seasons, library, Jellyfin import | done |
| 3 | Indexers (YTS, EZTV, The Pirate Bay via apibay, Torznab), release scoring, qBittorrent | done |
| 4 | Hardlink into `/data/Movies/Title (Year)` and `/data/Series/Title/Season N` (renaming optional, off), Jellyfin path refresh, remove after import, content blocking, 3-strike stall/import handling | done |
| 5 | RSS polling, retries, smarter backfill | partly (periodic search, blocklist on failure) |
| 6 | Subtitles (embedded English first, OpenSubtitles fallback) | done |
| 7 | Notifications, upgrades | todo |

Not planned: FlareSolverr. Cloudflare-protected sites (1337x, ExtraTorrent,
LimeTorrents, RuTracker) are not supported natively yet; add them through a
Torznab feed from Jackett/Prowlarr in the meantime.

## How it works

1. **Request** a movie, or seasons of a show, from Discover. seer stores it
   with its TMDB/IMDb/TVDB ids and the episode list.
2. **Search**: every enabled indexer is queried in parallel (by IMDb id where
   the site supports it). Each release is parsed (resolution, source, codec,
   season/episode) and checked against the quality profile: resolutions in
   order of preference (default 2160p then 1080p for movies, 1080p then 720p for TV), size limits, minimum seeders, blocked
   and preferred words. Cams are always rejected.
3. For a finished season with nothing on disk seer prefers a **season pack**,
   otherwise it grabs single episodes. Unaired episodes are skipped.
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
6. Every few hours (configurable) everything monitored and missing is
   searched again. Jellyfin is read on start and every 6 hours to mark what
   you already have.

Manual search on an item shows every release with its score and why it was
rejected, and lets you grab any of them.

## Running

```sh
docker run -p 8484:8484 -v ./config:/config -e SEER_AUTH_PASSWORD=secret ghcr.io/hjsielcken/seer:latest
```

Every merge to main publishes a new `latest` image (amd64), also tagged with
its commit as `sha-<commit>`. To build it yourself: `docker build -t seer .`

See `docker-compose.example.yml`; update with
`docker compose pull && docker compose up -d`. Then open http://localhost:8484, go to
Settings and fill in TMDB, qBittorrent and Jellyfin.

### Environment

| Variable | Default | |
|---|---|---|
| `SEER_LISTEN` | `:8484` | |
| `SEER_DATA_DIR` | `/config` | SQLite database lives here |
| `SEER_AUTH_USER` / `SEER_AUTH_PASSWORD` | `admin` / empty | Basic auth; open when the password is empty |
| `SEER_TMDB_API_KEY`, `SEER_QBIT_*`, `SEER_JELLYFIN_*` | | Seed the settings on first start |
| `SEER_DEBUG` | | Verbose logs |

### Web UI

- **Ctrl+K** searches your library and TMDB, **Ctrl+Shift+K** opens the
  commands (pages, actions, settings and whatever the open page can do). Use
  Cmd on a Mac. Typing `>` in search also switches to commands.
- Light and dark theme, following the device unless you pick one. With the
  Dark Reader extension on, seer shows its own dark theme and asks Dark Reader
  to leave the page alone; picking the light theme lets Dark Reader convert it.

## Development

```sh
cd web && npm install && npm run build   # or `npm run dev` (proxies /api to :8484)
cd .. && SEER_DATA_DIR=./data go run ./cmd/seer
go test ./...
```

Layout: `cmd/seer` (main), `internal/core` (requests, search, grab, poll),
`internal/release` (name parsing + scoring), `internal/indexer`,
`internal/qbit`, `internal/tmdb`, `internal/jellyfin`, `internal/store`
(SQLite), `internal/api` (HTTP), `web/` (Preact UI, embedded in the binary).
