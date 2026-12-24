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
