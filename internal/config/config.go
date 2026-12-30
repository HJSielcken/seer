// Package config holds the runtime settings of seer.
//
// Process-level settings (listen address, data dir, auth) come from
// environment variables. Integration and quality settings are stored in the
// database so they can be edited from the web UI; environment variables seed
// them on first start.
package config

import (
	"fmt"
	"net/netip"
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
	// TrustedProxies are the reverse proxies whose X-Forwarded-For is believed.
	TrustedProxies []netip.Prefix
	// SentryDSN is where the web app and the Android app report their errors.
	// Without one they report nothing.
	SentryDSN string
	// SetupUser and SetupPassword are the account that docker-compose.yml gives
	// a new Jellyfin and qBittorrent (internal/setup, core.SetUpJellyfin).
	SetupUser     string
	SetupPassword string
}

func LoadEnv() (Env, error) {
	proxies, err := ParseProxies(os.Getenv("SEER_TRUSTED_PROXY"))
	if err != nil {
		return Env{}, fmt.Errorf("SEER_TRUSTED_PROXY: %w", err)
	}
	return Env{
		Listen:         getenv("SEER_LISTEN", ":8484"),
		DataDir:        getenv("SEER_DATA_DIR", "/config"),
		AuthUser:       getenv("SEER_AUTH_USER", "admin"),
		AuthPassword:   os.Getenv("SEER_AUTH_PASSWORD"),
		TrustedProxies: proxies,
		SentryDSN:      strings.TrimSpace(os.Getenv("SEER_SENTRY_DSN")),
		SetupUser:      getenv("SEER_SETUP_USER", "admin"),
		SetupPassword:  os.Getenv("SEER_SETUP_PASSWORD"),
	}, nil
}

// ParseProxies reads a comma separated list of addresses and CIDR ranges.
func ParseProxies(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, v := range strings.Split(list, ",") {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if a, err := netip.ParseAddr(v); err == nil {
			a = a.Unmap()
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(v)
		if err != nil {
			return nil, fmt.Errorf("%q is not an IP address or range", v)
		}
		out = append(out, p)
	}
	return out, nil
}

// Settings is the user editable configuration, stored as JSON in the DB.
type Settings struct {
	TMDB        TMDB        `json:"tmdb"`
	QBittorrent QBittorrent `json:"qbittorrent"`
	Jellyfin    Jellyfin    `json:"jellyfin"`
	Indexers    Indexers    `json:"indexers"`
	Profile     Profile     `json:"profile"`
	Paths       Paths       `json:"paths"`
	Import      Import      `json:"import"`
	Subtitles   Subtitles   `json:"subtitles"`
	Notify      Notify      `json:"notify"`
	Users       Users       `json:"users"`
	MCP         MCP         `json:"mcp"`
	Play        Play        `json:"play"`
	// SearchIntervalMinutes controls how often wanted items are searched.
	SearchIntervalMinutes int `json:"searchIntervalMinutes"`
	// FeedIntervalMinutes is how often the newest releases of the indexers are
	// compared with what is missing; 0 = never.
	FeedIntervalMinutes int `json:"feedIntervalMinutes"`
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
	// PublicURL is used for "Open in Jellyfin" links (what your browser
	// uses, e.g. https://jellyfin.example.com). Defaults to URL.
	PublicURL string `json:"publicUrl"`
}

type Indexers struct {
	YTS   SiteIndexer `json:"yts"`
	EZTV  SiteIndexer `json:"eztv"`
	TPB   SiteIndexer `json:"tpb"`
	Lime  SiteIndexer `json:"limetorrents"`
	Leetx SiteIndexer `json:"1337x"`
	// RuTracker only searches for people with an account.
	RuTracker AccountIndexer `json:"rutracker"`
	Torznab   []Torznab      `json:"torznab"`
	// FlareSolverrURL is where FlareSolverr or Byparr is, which gets seer past
	// Cloudflare's check on the sites that are read as web pages.
	FlareSolverrURL string `json:"flareSolverrUrl"`
}

type SiteIndexer struct {
	Enabled bool `json:"enabled"`
	// BaseURL lets you switch to a mirror when a domain goes down.
	BaseURL string `json:"baseUrl"`
}

// AccountIndexer is a site that needs an account.
type AccountIndexer struct {
	SiteIndexer
	Username string `json:"username"`
	Password string `json:"password"`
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
	// Size limits in MB per hour of running time; 0 is no limit.
	MovieMinHour   int `json:"movieMinMBPerHour"`
	MovieMaxHour   int `json:"movieMaxMBPerHour"`
	EpisodeMinHour int `json:"episodeMinMBPerHour"`
	EpisodeMaxHour int `json:"episodeMaxMBPerHour"`
	// GoodHour is the size of a 1080p release, in MB per hour, from which it
	// loses no points for being small; other resolutions follow from it
	// (goodRatio in release). 0 never takes any.
	GoodHour int `json:"goodMBPerHour"`
	// PreferredWords add to the score, BlockedWords reject a release.
	PreferredWords []string `json:"preferredWords"`
	BlockedWords   []string `json:"blockedWords"`
	// PreferX265 favours smaller HEVC encodes.
	PreferX265 bool `json:"preferX265"`
	// WaitForDigital holds back movie searches until TMDB lists a digital
	// or physical release (or, without one, DigitalFallbackDays after the
	// cinema release), so cinema-only titles don't pull in cam rips.
	WaitForDigital      bool `json:"waitForDigital"`
	DigitalFallbackDays int  `json:"digitalFallbackDays"`
	// Languages a release may be in: ISO 639-1 codes, "original" for what the
	// title was made in and "multi" for several audio tracks. Empty accepts
	// every language. A name without a language is always accepted.
	Languages []string `json:"languages"`
	// Upgrades replaces files that seer downloaded by itself since it is on when a better release appears, until they are
	// in the first resolution from UpgradeUntil ("any", "webdl", "bluray" or
	// "remux") or a better source.
	Upgrades     bool   `json:"upgrades"`
	UpgradeUntil string `json:"upgradeUntil"`
}

type Paths struct {
	// Optional qBittorrent save paths; empty uses the category's path.
	MoviesSavePath string `json:"moviesSavePath"`
	TVSavePath     string `json:"tvSavePath"`
	// Library roots as seer sees them.
	MoviesLibrary string `json:"moviesLibrary"`
	TVLibrary     string `json:"tvLibrary"`
	// DownloadMap translates qBittorrent paths to seer paths when the two
	// containers mount the data differently. Empty = same paths.
	DownloadMap PathMap `json:"downloadMap"`
	// JellyfinMap translates seer paths to Jellyfin paths (e.g. /data -> /media).
	JellyfinMap PathMap `json:"jellyfinMap"`
}

type PathMap struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Apply rewrites p when it starts with From.
func (m PathMap) Apply(p string) string {
	if m.From == "" || !strings.HasPrefix(p, m.From) {
		return p
	}
	return m.To + strings.TrimPrefix(p, m.From)
}

// Back is the map the other way around.
func (m PathMap) Back() PathMap { return PathMap{From: m.To, To: m.From} }

type Subtitles struct {
	Enabled bool `json:"enabled"`
	// Languages as ISO 639-1 codes, e.g. ["en"] or ["en","nl"].
	Languages []string `json:"languages"`
	// OpenSubtitles.com: API key from opensubtitles.com/consumers, plus an
	// account for a larger daily download quota.
	OpenSubtitlesAPIKey   string `json:"openSubtitlesApiKey"`
	OpenSubtitlesUsername string `json:"openSubtitlesUsername"`
	OpenSubtitlesPassword string `json:"openSubtitlesPassword"`
	// SubVault (formerly Gestdown) has series and YIFY has movies. Neither
	// needs an account.
	SubVault bool `json:"subVault"`
	YIFY     bool `json:"yify"`
	// PreferNonHI prefers subtitles without hearing-impaired cues and strips
	// [SOUND] cues and SPEAKER: labels from downloads.
	PreferNonHI bool `json:"preferNonHI"`
	// Upgrade replaces a subtitle seer downloaded when a clearly better match
	// turns up in the weeks after.
	Upgrade bool `json:"upgrade"`
}

// Notify sends events to webhooks.
type Notify struct {
	// SeerURL is seer's public URL: how people reach it, for links in
	// notifications.
	SeerURL  string    `json:"seerUrl"`
	Webhooks []Webhook `json:"webhooks"`
	Email    Email     `json:"email"`
}

// Email sends notifications over SMTP. With SMTPS off, STARTTLS is used
// when the server offers it (port 587); SMTPS is TLS from the start (465).
type Email struct {
	Enabled            bool   `json:"enabled"`
	Host               string `json:"host"`
	Port               int    `json:"port"`
	Username           string `json:"username"`
	Password           string `json:"password"`
	SMTPS              bool   `json:"smtps"`
	InsecureSkipVerify bool   `json:"insecureSkipVerify"`
	From               string `json:"from"` // "seer <noreply@example.com>"
	// To receives every event (subject to Events); users with an email
	// address also get mail about their own requests.
	To     []string `json:"to"`
	Events []string `json:"events"`
}

// Webhook is one notification target. Format is "json" (seer's own
// payload), "discord", "ntfy" (plain text, title in a header) or "gotify".
// Events limits which kinds are sent; empty sends all.
type Webhook struct {
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Format string   `json:"format"`
	Token  string   `json:"token"` // gotify app token or ntfy access token
	Events []string `json:"events"`
}

// MCP is the server that lets Claude look into seer (internal/mcp).
type MCP struct {
	Enabled bool `json:"enabled"`
}

// Play is watching what is in the library, in seer itself.
type Play struct {
	Enabled bool `json:"enabled"`
	// Cast adds the Chromecasts in the network.
	Cast bool `json:"cast"`
	// Chromecasts are the addresses of Chromecasts ("host" or "host:port"),
	// for when seer can't find them by itself. In a container it only can with
	// network_mode: host.
	Chromecasts []string `json:"chromecasts"`
	// CastApp is the app ID of seer's own player for the TV, from Google's
	// Cast developer console. Empty uses SEER_CAST_APP, or else Google's player.
	CastApp string `json:"castApp"`
	Stream  Stream `json:"stream"`
}

// Stream is watching a torrent while it comes in, without a download.
type Stream struct {
	Enabled bool `json:"enabled"`
	// BufferMB is how much memory each stream may take, and Streams how many
	// there can be at once.
	BufferMB int `json:"bufferMB"`
	Streams  int `json:"streams"`
	// DownloadKB is the most that comes in a second; 0 is no limit. UploadKB is how
	// much others get back meanwhile; 0 is nothing. Both are for all streams together.
	DownloadKB int `json:"downloadKB"`
	UploadKB   int `json:"uploadKB"`
	// QBittorrentLimits has a lower limit of qBittorrent count too, the one it has at that
	// moment: it can have others at night.
	QBittorrentLimits bool `json:"qbittorrentLimits"`
	// Port is where others can reach seer for it, when the router lets them; 0 is
	// any.
	Port int `json:"port"`
}

// Users controls who may sign in with Jellyfin and what they may request.
type Users struct {
	// DefaultPermissions are given to Jellyfin users seen for the first
	// time (Jellyfin admins are always admins).
	DefaultPermissions []string `json:"defaultPermissions"`
	// AutoApprove is the old switch for new users; kept for old settings.
	AutoApprove bool `json:"autoApprove,omitempty"`
	// WeeklyLimit caps requests per user per 7 days; 0 = no limit. Users
	// who can manage requests have no limit.
	WeeklyLimit int `json:"weeklyLimit"`
	// Allowed restricts sign-in to these Jellyfin usernames; empty = all.
	Allowed []string `json:"allowed"`
}

type Import struct {
	// RenameFiles renames files to "{Title} - S01E02 - {Episode} {Quality}" /
	// "{Title} ({Year}) - {Quality}"; off keeps the release file name.
	RenameFiles bool `json:"renameFiles"`
	// RemoveAfterImport deletes the torrent and its data from qBittorrent
	// once the files are hardlinked into the library.
	RemoveAfterImport bool `json:"removeAfterImport"`
	// BlockedExtensions reject a torrent as soon as its file list is known.
	BlockedExtensions []string `json:"blockedExtensions"`
	// StrikeLimit is how many 5 minute checks a torrent may be stalled
	// without progress before it is removed, blocklisted and replaced.
	StrikeLimit int `json:"strikeLimit"`
	// MinFreeGB is how much disk space stays free: a download that would go
	// below it waits. 0 = no limit.
	MinFreeGB int `json:"minFreeGB"`
}

// Default returns settings seeded from environment variables.
func Default() Settings {
	return Settings{
		TMDB: TMDB{
			APIKey:   os.Getenv("SEER_TMDB_API_KEY"),
			Language: getenv("SEER_TMDB_LANGUAGE", "en-US"),
			Region:   getenv("SEER_TMDB_REGION", "NL"),
		},
		QBittorrent: QBittorrent{
			URL:           getenv("SEER_QBIT_URL", "http://qbittorrent:8888"),
			Username:      getenv("SEER_QBIT_USERNAME", getenv("SEER_SETUP_USER", "admin")),
			Password:      getenv("SEER_QBIT_PASSWORD", os.Getenv("SEER_SETUP_PASSWORD")),
			MovieCategory: getenv("SEER_QBIT_MOVIE_CATEGORY", "movies"),
			TVCategory:    getenv("SEER_QBIT_TV_CATEGORY", "series"),
		},
		Jellyfin: Jellyfin{
			URL:       os.Getenv("SEER_JELLYFIN_URL"),
			APIKey:    os.Getenv("SEER_JELLYFIN_API_KEY"),
			PublicURL: os.Getenv("SEER_JELLYFIN_PUBLIC_URL"),
		},
		Indexers: Indexers{
			YTS:  SiteIndexer{Enabled: true, BaseURL: getenv("SEER_YTS_URL", "https://movies-api.accel.li")},
			EZTV: SiteIndexer{Enabled: true, BaseURL: getenv("SEER_EZTV_URL", "https://eztvx.to")},
			TPB:  SiteIndexer{Enabled: true, BaseURL: getenv("SEER_APIBAY_URL", "https://apibay.org")},
			Lime: SiteIndexer{Enabled: true, BaseURL: getenv("SEER_LIMETORRENTS_URL", "https://www.limetorrents.fun")},
			// These need FlareSolverr or an account first.
			Leetx: SiteIndexer{BaseURL: getenv("SEER_1337X_URL", "https://1337x.to")},
			RuTracker: AccountIndexer{SiteIndexer: SiteIndexer{BaseURL: getenv("SEER_RUTRACKER_URL", "https://rutracker.org")},
				Username: os.Getenv("SEER_RUTRACKER_USERNAME"), Password: os.Getenv("SEER_RUTRACKER_PASSWORD")},
			FlareSolverrURL: os.Getenv("SEER_FLARESOLVERR_URL"),
		},
		Profile: Profile{
			Resolutions:         splitList(getenv("SEER_MOVIE_RESOLUTIONS", "2160p,1080p")),
			TVResolutions:       splitList(getenv("SEER_TV_RESOLUTIONS", "1080p,720p")),
			MinSeeders:          atoi(getenv("SEER_MIN_SEEDERS", "1")),
			MovieMinHour:        250,
			MovieMaxHour:        25000,
			EpisodeMinHour:      150,
			EpisodeMaxHour:      8000,
			GoodHour:            4000,
			WaitForDigital:      getenv("SEER_WAIT_FOR_DIGITAL", "true") == "true",
			DigitalFallbackDays: 90,
			Languages:           []string{"original", "en", "multi"},
			UpgradeUntil:        "webdl",
			BlockedWords:        []string{"hdcam", "telesync", "hdts", "telecine", "screener", "dvdscr", "workprint"},
		},
		Paths: Paths{
			MoviesSavePath: os.Getenv("SEER_MOVIES_SAVE_PATH"),
			TVSavePath:     os.Getenv("SEER_TV_SAVE_PATH"),
			MoviesLibrary:  getenv("SEER_MOVIES_LIBRARY", "/data/Movies"),
			TVLibrary:      getenv("SEER_TV_LIBRARY", "/data/Series"),
			JellyfinMap:    PathMap{From: getenv("SEER_JELLYFIN_MAP_FROM", "/data"), To: getenv("SEER_JELLYFIN_MAP_TO", "/data")},
		},
		Users:  Users{DefaultPermissions: []string{"request"}},
		Notify: Notify{SeerURL: os.Getenv("SEER_PUBLIC_URL"), Email: Email{Port: 587, Events: []string{"requested", "imported", "failed"}}},
		Subtitles: Subtitles{
			Enabled:               true,
			Languages:             splitList(getenv("SEER_SUBTITLE_LANGUAGES", "en")),
			OpenSubtitlesAPIKey:   os.Getenv("SEER_OPENSUBTITLES_API_KEY"),
			OpenSubtitlesUsername: os.Getenv("SEER_OPENSUBTITLES_USERNAME"),
			OpenSubtitlesPassword: os.Getenv("SEER_OPENSUBTITLES_PASSWORD"),
			SubVault:              true,
			YIFY:                  true,
			PreferNonHI:           true,
			Upgrade:               true,
		},
		Import: Import{
			RemoveAfterImport: true,
			StrikeLimit:       3,
			MinFreeGB:         10,
			BlockedExtensions: []string{".exe", ".scr", ".bat", ".cmd", ".com", ".lnk", ".msi", ".ps1", ".vbs", ".js",
				".jar", ".apk", ".dll", ".zip", ".rar", ".7z", ".iso", ".img", ".dmg"},
		},
		Play: Play{
			Enabled:     true,
			Cast:        true,
			Chromecasts: splitList(os.Getenv("SEER_CHROMECASTS")),
			Stream:      Stream{Enabled: true, BufferMB: 1024, Streams: 2, UploadKB: 512, QBittorrentLimits: true},
		},
		SearchIntervalMinutes: 360,
		FeedIntervalMinutes:   30,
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

// Secrets are the values in the settings that nobody else may see. A new
// password, key or token has to be added here (TestSecrets).
func (s Settings) Secrets() []string {
	out := []string{s.TMDB.APIKey, s.QBittorrent.Password, s.Jellyfin.APIKey, s.Indexers.RuTracker.Password,
		s.Subtitles.OpenSubtitlesAPIKey, s.Subtitles.OpenSubtitlesPassword, s.Notify.Email.Password}
	for _, t := range s.Indexers.Torznab {
		out = append(out, t.APIKey)
	}
	for _, w := range s.Notify.Webhooks {
		// Whoever has the address of a Discord webhook can post to it.
		out = append(out, w.Token, w.URL)
	}
	return out
}
