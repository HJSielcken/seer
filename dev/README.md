# Dev stack

The same [`docker-compose.yml`](../docker-compose.yml) as for everybody, with seer built
from the code (`changes.yml`).

```sh
cd dev
cp .env.example .env        # put your TMDB key in it
docker compose up -d --build
```

| | URL |
|---|---|
| seer | http://localhost:8484 |
| qBittorrent | http://localhost:8888 |
| Jellyfin | http://localhost:8096 |

You sign in to all three with `admin` / `adminadmin`, as in `.env`. seer lets you in once
Jellyfin has started, after about half a minute.

The settings are in `dev/config` and all media in `dev/data`. `docker compose down` and
delete both folders to start fresh.

Note: torrents really download, over your own connection (no VPN), like on the server.
