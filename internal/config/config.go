// Package config holds the runtime settings of seer.
//
// Process-level settings (listen address, data dir, auth) come from
// environment variables. Integration and quality settings are stored in the
// database so they can be edited from the web UI; environment variables seed
// them on first start.
package config

import (
	"os"
	"strconv"
	"strings"
)

// Env holds settings that only make sense at process start.
type Env struct {
	Listen       string
	DataDir      string
	AuthUser     string
	AuthPassword string
}

func LoadEnv() Env {
	return Env{
		Listen:       getenv("SEER_LISTEN", ":8484"),
		DataDir:      getenv("SEER_DATA_DIR", "/config"),
		AuthUser:     getenv("SEER_AUTH_USER", "admin"),
		AuthPassword: os.Getenv("SEER_AUTH_PASSWORD"),
	}
}

// Settings is the user editable configuration, stored as JSON in the DB.
type Settings struct {
	TMDB        TMDB        `json:"tmdb"`
	QBittorrent QBittorrent `json:"qbittorrent"`
	Jellyfin    Jellyfin    `json:"jellyfin"`
	Indexers    Indexers    `json:"indexers"`
	Profile     Profile     `json:"profile"`
	Paths       Paths       `json:"paths"`
	// SearchIntervalMinutes controls how often wanted items are searched.
	SearchIntervalMinutes int `json:"searchIntervalMinutes"`
}

type TMDB struct {
	// APIKey accepts either a v3 API key or a v4 read access token.
	APIKey   string `json:"apiKey"`
	Language string `json:"language"`
	Region   string `json:"region"`
}

type QBittorrent struct {
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
	// Categories per media type; with automatic torrent management qBittorrent
	// uses the category's save path.
	MovieCategory string `json:"movieCategory"`
	TVCategory    string `json:"tvCategory"`
}

type Jellyfin struct {
	URL    string `json:"url"`
	APIKey string `json:"apiKey"`
}

type Indexers struct {
	YTS     SiteIndexer `json:"yts"`
	EZTV    SiteIndexer `json:"eztv"`
	TPB     SiteIndexer `json:"tpb"`
	Torznab []Torznab   `json:"torznab"`
}

type SiteIndexer struct {
	Enabled bool `json:"enabled"`
	// BaseURL lets you switch to a mirror when a domain goes down.
	BaseURL string `json:"baseUrl"`
}

// Torznab is a generic Torznab feed, e.g. a Jackett or Prowlarr indexer.
type Torznab struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	APIKey  string `json:"apiKey"`
	Enabled bool   `json:"enabled"`
}

// Profile is the single quality profile used to pick releases.
type Profile struct {
	// Resolutions in order of preference for movies and for TV, e.g.
	// ["2160p","1080p"]. Resolutions not listed are rejected.
	Resolutions   []string `json:"resolutions"`
	TVResolutions []string `json:"tvResolutions"`
	MinSeeders    int      `json:"minSeeders"`
	MovieMinMB    int      `json:"movieMinMB"`
	MovieMaxMB    int      `json:"movieMaxMB"`
	EpisodeMinMB  int      `json:"episodeMinMB"`
	EpisodeMaxMB  int      `json:"episodeMaxMB"`
	// PreferredWords add to the score, BlockedWords reject a release.
	PreferredWords []string `json:"preferredWords"`
	BlockedWords   []string `json:"blockedWords"`
	// PreferX265 favours smaller HEVC encodes.
	PreferX265 bool `json:"preferX265"`
}

type Paths struct {
	MoviesSavePath string `json:"moviesSavePath"`
	TVSavePath     string `json:"tvSavePath"`
}

// Default returns settings seeded from environment variables.
func Default() Settings {
	return Settings{
		TMDB: TMDB{
			APIKey:   os.Getenv("SEER_TMDB_API_KEY"),
			Language: getenv("SEER_TMDB_LANGUAGE", "en-US"),
			Region:   os.Getenv("SEER_TMDB_REGION"),
		},
		QBittorrent: QBittorrent{
			URL:           getenv("SEER_QBIT_URL", "http://qbittorrent:8888"),
			Username:      getenv("SEER_QBIT_USERNAME", "admin"),
			Password:      os.Getenv("SEER_QBIT_PASSWORD"),
			MovieCategory: getenv("SEER_QBIT_MOVIE_CATEGORY", "movies"),
			TVCategory:    getenv("SEER_QBIT_TV_CATEGORY", "series"),
		},
		Jellyfin: Jellyfin{
			URL:    os.Getenv("SEER_JELLYFIN_URL"),
			APIKey: os.Getenv("SEER_JELLYFIN_API_KEY"),
		},
		Indexers: Indexers{
			YTS:  SiteIndexer{Enabled: true, BaseURL: getenv("SEER_YTS_URL", "https://movies-api.accel.li")},
			EZTV: SiteIndexer{Enabled: true, BaseURL: getenv("SEER_EZTV_URL", "https://eztvx.to")},
			TPB:  SiteIndexer{Enabled: true, BaseURL: getenv("SEER_APIBAY_URL", "https://apibay.org")},
		},
		Profile: Profile{
			Resolutions:   splitList(getenv("SEER_MOVIE_RESOLUTIONS", "2160p,1080p")),
			TVResolutions: splitList(getenv("SEER_TV_RESOLUTIONS", "1080p")),
			MinSeeders:    atoi(getenv("SEER_MIN_SEEDERS", "1")),
			MovieMinMB:    500,
			MovieMaxMB:    50000,
			EpisodeMinMB:  100,
			EpisodeMaxMB:  6000,
			BlockedWords:  []string{"hdcam", "telesync", "hdts", "telecine", "screener", "dvdscr", "workprint"},
		},
		Paths: Paths{
			MoviesSavePath: os.Getenv("SEER_MOVIES_SAVE_PATH"),
			TVSavePath:     os.Getenv("SEER_TV_SAVE_PATH"),
		},
		SearchIntervalMinutes: 360,
	}
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
