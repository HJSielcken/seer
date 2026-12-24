# Development

```sh
cd web && npm install && npm run build   # or `npm run dev` (proxies /api to :8484)
cd .. && SEER_DATA_DIR=./data go run ./cmd/seer
go test ./...
```

Layout: `cmd/seer` (main), `internal/core` (requests, search, grab, poll),
`internal/release` (name parsing + scoring), `internal/indexer`,
`internal/qbit`, `internal/arr` (reads Sonarr and Radarr), `internal/tmdb`, `internal/jellyfin`, `internal/store`
(SQLite), `internal/webpush` (notifications to browsers), `internal/play` (playing in the browser and on a TV), `internal/cast` (finds and steers Chromecasts), `internal/api` (HTTP), `internal/mcp` (the MCP server, its sign-in and the components it shows, in `ui/`), `web/` (Preact UI, embedded in the binary).

## The Android app

The app is in `app/`, on Kotlin that knows nothing of Android in `core/`: the
texts (`core/strings/en.json`, which the web app reads too), the order of pages
and menus, how things are written, and the client of the API.

`./gradlew :app:assembleDebug` builds it with the Android SDK, and
`./gradlew :app:recordRoborazziDebug -Pscreenshots` draws every screen. A pull
request gets the APK in a comment, and the screenshots with the label
`screenshots`. `CLAUDE.md` says how the web app and the app stay in sync.
