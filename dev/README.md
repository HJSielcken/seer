# Dev stack

seer, qBittorrent and Jellyfin, wired together and ready to use.

```sh
cd dev
cp .env.example .env        # put your TMDB key in it
docker compose up -d --build
docker compose logs -f setup   # prints the URLs when done (~30 s)
```

| | URL | Login |
|---|---|---|
| seer | http://localhost:8484 | none (or `admin` / `SEER_AUTH_PASSWORD`) |
| qBittorrent | http://localhost:8888 | none from LAN/Docker; `admin` / `adminadmin` otherwise |
| Jellyfin | http://localhost:8096 | `admin` / `admin` |

What is preconfigured:

- **qBittorrent**: WebUI on 8888, categories `movies` → `/data/torrents/Movies`
  and `series` → `/data/torrents/Series`, incomplete downloads in
  `/data/torrents/incomplete`, automatic torrent management on, 3 active
  downloads. Same layout as the server.
- **Jellyfin**: wizard done, libraries *Movies* (`/data/Movies`) and *Shows*
  (`/data/Series`), an API key named `seer`.
- **seer**: talks to both; libraries `/data/Movies` and `/data/Series`, so
  imports are real hardlinks you can watch in Jellyfin.

All state is in `dev/state` and all media in `dev/data`. `docker compose down`
and delete both folders to start fresh.

Note: torrents really download, over your own connection (no VPN), like on
the server.
