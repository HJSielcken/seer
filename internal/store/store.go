// Package store persists seer's state in SQLite.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/HJSielcken/seer/internal/config"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

// Open opens (and migrates) the database at path. Use ":memory:" in tests.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite handles one writer at a time; a single connection avoids
	// SQLITE_BUSY and keeps in-memory test databases shared.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

var migrations = []string{
	`CREATE TABLE settings (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		data TEXT NOT NULL
	);
	CREATE TABLE media (
		id INTEGER PRIMARY KEY,
		type TEXT NOT NULL CHECK (type IN ('movie','tv')),
		tmdb_id INTEGER NOT NULL,
		imdb_id TEXT NOT NULL DEFAULT '',
		tvdb_id INTEGER NOT NULL DEFAULT 0,
		title TEXT NOT NULL,
		original_title TEXT NOT NULL DEFAULT '',
		year INTEGER NOT NULL DEFAULT 0,
		overview TEXT NOT NULL DEFAULT '',
		poster_path TEXT NOT NULL DEFAULT '',
		backdrop_path TEXT NOT NULL DEFAULT '',
		release_date TEXT NOT NULL DEFAULT '',
		monitored INTEGER NOT NULL DEFAULT 1,
		has_file INTEGER NOT NULL DEFAULT 0,
		jellyfin_id TEXT NOT NULL DEFAULT '',
		added_at TIMESTAMP NOT NULL,
		last_search_at TIMESTAMP,
		UNIQUE (type, tmdb_id)
	);
	CREATE TABLE episodes (
		id INTEGER PRIMARY KEY,
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		season INTEGER NOT NULL,
		episode INTEGER NOT NULL,
		title TEXT NOT NULL DEFAULT '',
		air_date TEXT NOT NULL DEFAULT '',
		monitored INTEGER NOT NULL DEFAULT 0,
		has_file INTEGER NOT NULL DEFAULT 0,
		UNIQUE (media_id, season, episode)
	);
	CREATE TABLE requests (
		id INTEGER PRIMARY KEY,
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		seasons TEXT NOT NULL DEFAULT '[]',
		requested_by TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMP NOT NULL
	);
	CREATE TABLE downloads (
		id INTEGER PRIMARY KEY,
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		season INTEGER,
		episodes TEXT NOT NULL DEFAULT '[]',
		title TEXT NOT NULL,
		indexer TEXT NOT NULL,
		info_hash TEXT NOT NULL,
		size INTEGER NOT NULL DEFAULT 0,
		resolution TEXT NOT NULL DEFAULT '',
		score INTEGER NOT NULL DEFAULT 0,
		status TEXT NOT NULL,
		progress REAL NOT NULL DEFAULT 0,
		eta INTEGER NOT NULL DEFAULT 0,
		save_path TEXT NOT NULL DEFAULT '',
		content_path TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		added_at TIMESTAMP NOT NULL,
		updated_at TIMESTAMP NOT NULL
	);
	CREATE INDEX downloads_status ON downloads(status);
	CREATE INDEX downloads_hash ON downloads(info_hash);
	CREATE TABLE blocklist (
		info_hash TEXT PRIMARY KEY,
		media_id INTEGER,
		title TEXT NOT NULL DEFAULT '',
		reason TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMP NOT NULL
	);`,
	`ALTER TABLE downloads ADD COLUMN files_checked INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE downloads ADD COLUMN strikes INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE downloads ADD COLUMN strike_progress REAL NOT NULL DEFAULT -1;
	ALTER TABLE downloads ADD COLUMN strike_checked_at TIMESTAMP;
	CREATE TABLE files (
		id INTEGER PRIMARY KEY,
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		season INTEGER,
		episode INTEGER,
		path TEXT NOT NULL UNIQUE,
		size INTEGER NOT NULL DEFAULT 0,
		release TEXT NOT NULL DEFAULT '',
		resolution TEXT NOT NULL DEFAULT '',
		download_id INTEGER,
		added_at TIMESTAMP NOT NULL
	);
	CREATE INDEX files_media ON files(media_id);`,
	`ALTER TABLE files ADD COLUMN subtitles TEXT NOT NULL DEFAULT '{}';
	ALTER TABLE files ADD COLUMN subs_checked_at TIMESTAMP;`,
	`ALTER TABLE downloads ADD COLUMN client_hash TEXT NOT NULL DEFAULT '';`,
	`CREATE TABLE events (
		id INTEGER PRIMARY KEY,
		at TIMESTAMP NOT NULL,
		kind TEXT NOT NULL,
		media_id INTEGER NOT NULL DEFAULT 0,
		title TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX events_at ON events(at);
	CREATE INDEX events_media ON events(media_id);`,
	`ALTER TABLE requests ADD COLUMN status TEXT NOT NULL DEFAULT 'approved';
	ALTER TABLE requests ADD COLUMN user_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE requests ADD COLUMN decided_by TEXT NOT NULL DEFAULT '';
	CREATE TABLE users (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		admin INTEGER NOT NULL DEFAULT 0,
		auto_approve INTEGER NOT NULL DEFAULT 0,
		email TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMP NOT NULL,
		last_seen TIMESTAMP
	);
	CREATE TABLE sessions (
		token TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		expires TIMESTAMP NOT NULL
	);`,
	`ALTER TABLE users ADD COLUMN permissions TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE users ADD COLUMN notify_events TEXT NOT NULL DEFAULT '["approved","declined","imported"]';
	ALTER TABLE users ADD COLUMN notify_all INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN jellyfin_admin INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE users ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;
	UPDATE users SET jellyfin_admin = admin;
	UPDATE users SET permissions = '["request","auto_approve"]' WHERE auto_approve = 1 AND admin = 0;
	UPDATE users SET permissions = '["request"]' WHERE auto_approve = 0 AND admin = 0;`,
	`ALTER TABLE users ADD COLUMN gone INTEGER NOT NULL DEFAULT 0;`,
	// SQLite hands out the id of a deleted last row again, so history of a
	// removed title ended up at the next one added. media_ids remembers the
	// highest id ever deleted (see UpsertMedia), deleting detaches history,
	// and the update repairs rows that already point at another title.
	`CREATE TABLE media_ids (last INTEGER NOT NULL);
	INSERT INTO media_ids VALUES (0);
	CREATE TRIGGER media_deleted AFTER DELETE ON media BEGIN
		UPDATE media_ids SET last = MAX(last, OLD.id);
		UPDATE events SET media_id = 0 WHERE media_id = OLD.id;
	END;
	UPDATE events SET media_id = 0 WHERE media_id != 0 AND NOT EXISTS (
		SELECT 1 FROM media m WHERE m.id = events.media_id
			AND events.title = m.title || CASE WHEN m.year > 0 THEN ' (' || m.year || ')' ELSE '' END);`,
	// Quality per title, and releases blocked by name (Sonarr and Radarr
	// don't always know the hash).
	`ALTER TABLE media ADD COLUMN resolutions TEXT NOT NULL DEFAULT '[]';
	CREATE TABLE blocked_names (
		name TEXT PRIMARY KEY,
		media_id INTEGER,
		title TEXT NOT NULL DEFAULT '',
		reason TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMP NOT NULL
	);`,
	// Requests outlive their title: media_id becomes 0 and the other columns
	// remember what it was (see DeleteMedia). SQLite can't drop a foreign key,
	// so the table is made again.
	`CREATE TABLE requests_new (
		id INTEGER PRIMARY KEY,
		media_id INTEGER NOT NULL DEFAULT 0,
		seasons TEXT NOT NULL DEFAULT '[]',
		requested_by TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMP NOT NULL,
		status TEXT NOT NULL DEFAULT 'approved',
		user_id TEXT NOT NULL DEFAULT '',
		decided_by TEXT NOT NULL DEFAULT '',
		type TEXT NOT NULL DEFAULT '',
		tmdb_id INTEGER NOT NULL DEFAULT 0,
		title TEXT NOT NULL DEFAULT '',
		year INTEGER NOT NULL DEFAULT 0,
		poster_path TEXT NOT NULL DEFAULT ''
	);
	INSERT INTO requests_new (id, media_id, seasons, requested_by, created_at, status, user_id, decided_by)
		SELECT id, media_id, seasons, requested_by, created_at, status, user_id, decided_by FROM requests;
	DROP TABLE requests;
	ALTER TABLE requests_new RENAME TO requests;
	CREATE INDEX requests_media ON requests(media_id);`,
	// What to do with episodes that appear later (see NewSeasons), and what
	// a request for a series is about when it isn't a list of seasons.
	`ALTER TABLE media ADD COLUMN new_episodes TEXT NOT NULL DEFAULT 'seasons';
	ALTER TABLE requests ADD COLUMN monitor TEXT NOT NULL DEFAULT '';`,
	// Which subtitles are for the hearing-impaired, and what cleaned ones
	// looked like before. Checked files are checked again to fill it in.
	`ALTER TABLE files ADD COLUMN subtitles_hi TEXT NOT NULL DEFAULT '{}';
	CREATE TABLE subtitle_originals (
		file_id INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
		lang TEXT NOT NULL,
		source TEXT NOT NULL,
		path TEXT NOT NULL DEFAULT '',
		data BLOB NOT NULL,
		PRIMARY KEY (file_id, lang)
	);
	UPDATE files SET subs_checked_at = NULL WHERE subtitles NOT LIKE '%"missing"%';`,
	// subtitles_hi is now about each track inside the video ("track:3")
	// instead of each language; checking the files again fills it in.
	`UPDATE files SET subs_checked_at = NULL, subtitles_hi = '{}' WHERE subtitles NOT LIKE '%"missing"%';`,
	// Blacklisted subtitles, by their text: the same one can be on more than
	// one site. subtitle_ids remembers which download had which text, so a
	// blacklisted one isn't downloaded again to find out.
	`CREATE TABLE subtitle_blocklist (
		hash TEXT PRIMARY KEY,
		media_id INTEGER NOT NULL,
		season INTEGER,
		episode INTEGER,
		lang TEXT NOT NULL,
		name TEXT NOT NULL
	);
	CREATE TABLE subtitle_ids (
		provider TEXT NOT NULL,
		sub_id TEXT NOT NULL,
		hash TEXT NOT NULL,
		release TEXT NOT NULL,
		PRIMARY KEY (provider, sub_id)
	);`,
	// What a title was made in, when seer last looked for a better version of
	// it, and which downloads replace a file. subtitle_scores remembers how
	// well a subtitle matched that seer picked by itself, outages what is
	// broken and whether people were told.
	`ALTER TABLE media ADD COLUMN original_language TEXT NOT NULL DEFAULT '';
	ALTER TABLE media ADD COLUMN upgrade_checked_at TIMESTAMP;
	ALTER TABLE downloads ADD COLUMN upgrade INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE subtitle_scores (
		file_id INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
		lang TEXT NOT NULL,
		score REAL NOT NULL,
		hash TEXT NOT NULL,
		added_at TIMESTAMP NOT NULL,
		checked_at TIMESTAMP NOT NULL,
		PRIMARY KEY (file_id, lang)
	);
	CREATE TABLE outages (
		key TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		detail TEXT NOT NULL,
		since TIMESTAMP NOT NULL,
		told INTEGER NOT NULL DEFAULT 0
	);`,
	// What people report and are told: problems, why a request was declined,
	// browsers that get push messages, followed collections, and titles that
	// are no longer suggested for clean-up.
	`ALTER TABLE requests ADD COLUMN reason TEXT NOT NULL DEFAULT '';
	CREATE TABLE problems (
		id INTEGER PRIMARY KEY,
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		season INTEGER,
		episode INTEGER,
		kind TEXT NOT NULL,
		text TEXT NOT NULL,
		user_id TEXT NOT NULL,
		user_name TEXT NOT NULL,
		tell INTEGER NOT NULL,
		status TEXT NOT NULL,
		answer TEXT NOT NULL DEFAULT '',
		answered_by TEXT NOT NULL DEFAULT '',
		answered_at TIMESTAMP,
		created_at TIMESTAMP NOT NULL
	);
	CREATE INDEX problems_media ON problems(media_id);
	CREATE TABLE push_subscriptions (
		endpoint TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		p256dh TEXT NOT NULL,
		auth TEXT NOT NULL,
		device TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL
	);
	CREATE TABLE followed_collections (
		tmdb_id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		known TEXT NOT NULL,
		user_id TEXT NOT NULL,
		user_name TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL
	);
	CREATE TABLE kept_titles (
		media_id INTEGER PRIMARY KEY REFERENCES media(id) ON DELETE CASCADE,
		kept_by TEXT NOT NULL,
		kept_at TIMESTAMP NOT NULL
	);`,
	// Genres and rating, to sort and filter the library by (see MediaInfo).
	`CREATE TABLE media_info (
		media_id INTEGER PRIMARY KEY REFERENCES media(id) ON DELETE CASCADE,
		genres TEXT NOT NULL DEFAULT '[]',
		rating REAL NOT NULL DEFAULT 0,
		found INTEGER NOT NULL DEFAULT 0,
		checked_at TIMESTAMP NOT NULL
	);`,
	// Running times in minutes, 0 when unknown. The size limits are per hour
	// from here on; the old ones are carried over for a movie of two hours and
	// an episode of 45 minutes, in steps of 50 MB.
	`ALTER TABLE media ADD COLUMN runtime INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE episodes ADD COLUMN runtime INTEGER NOT NULL DEFAULT 0;
	` + perHour("movieMinMB", 2) + perHour("movieMaxMB", 2) + perHour("episodeMinMB", 0.75) + perHour("episodeMaxMB", 0.75),
	// History took the place of the list of old downloads. What it had no
	// line for, such as a cancelled download, gets one. dismissed is for a
	// failed download that no longer needs attention.
	`ALTER TABLE downloads ADD COLUMN dismissed INTEGER NOT NULL DEFAULT 0;
	INSERT INTO events (at, kind, media_id, title, detail)
	SELECT d.updated_at,
		CASE WHEN d.status = 'failed' THEN 'failed' WHEN d.status = 'removed' THEN 'cancelled' WHEN d.upgrade THEN 'upgraded' ELSE 'imported' END,
		m.id, m.title || CASE WHEN m.year > 0 THEN ' (' || m.year || ')' ELSE '' END,
		CASE WHEN d.season IS NULL THEN '' WHEN json_array_length(d.episodes) = 1
			THEN printf('S%02dE%02d · ', d.season, json_extract(d.episodes, '$[0]')) ELSE printf('S%02d · ', d.season) END
			|| d.title || CASE WHEN d.status = 'failed' THEN ': ' || d.error ELSE '' END
	FROM downloads d JOIN media m ON m.id = d.media_id
	WHERE d.status IN ('failed', 'imported', 'removed') AND NOT EXISTS (
		SELECT 1 FROM events e WHERE e.media_id = d.media_id AND instr(e.detail, d.title) > 0 AND (
			e.kind = d.status OR d.status = 'imported' AND e.kind = 'upgraded'));`,
	// Downloads that were moved to another title: the releases that title
	// doesn't want, which others may, and which file is which episode.
	`CREATE TABLE wrong_releases (
		info_hash TEXT NOT NULL,
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		title TEXT NOT NULL,
		reason TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL,
		PRIMARY KEY (info_hash, media_id)
	);
	ALTER TABLE downloads ADD COLUMN file_map TEXT NOT NULL DEFAULT '[]';`,
	// Files that were there already, which seer learned of from Jellyfin.
	`ALTER TABLE files ADD COLUMN found INTEGER NOT NULL DEFAULT 0;`,
	// Other titles from TMDB, to recognise releases by.
	`ALTER TABLE media ADD COLUMN alt_titles TEXT NOT NULL DEFAULT '[]';
	ALTER TABLE media ADD COLUMN alt_titles_at TIMESTAMP;`,
	// Claude's sign-ins to the MCP server. Tokens are kept as hashes.
	`CREATE TABLE mcp_key (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		key BLOB NOT NULL
	);
	CREATE TABLE mcp_connections (
		id INTEGER PRIMARY KEY,
		user_id TEXT NOT NULL,
		client TEXT NOT NULL,
		client_hash TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL,
		used_at TIMESTAMP NOT NULL
	);
	CREATE TABLE mcp_tokens (
		hash TEXT PRIMARY KEY,
		connection_id INTEGER NOT NULL REFERENCES mcp_connections(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		expires TIMESTAMP NOT NULL
	);
	CREATE INDEX mcp_tokens_connection ON mcp_tokens(connection_id);`,
	// What playing remembers: what is on a TV, and how somebody wants subtitles.
	`CREATE TABLE play_state (
		key TEXT PRIMARY KEY,
		data TEXT NOT NULL
	);`,
	// What somebody doesn't want to see. It may not be in the library, so it
	// has its own title and poster.
	`CREATE TABLE hidden_titles (
		user_id TEXT NOT NULL,
		type TEXT NOT NULL,
		tmdb_id INTEGER NOT NULL,
		title TEXT NOT NULL,
		year INTEGER NOT NULL DEFAULT 0,
		poster_path TEXT NOT NULL DEFAULT '',
		hidden_at TIMESTAMP NOT NULL,
		PRIMARY KEY (user_id, type, tmdb_id)
	);`,
	// Titles that somebody removed while Jellyfin may still have them. A sync
	// leaves them out, until they are added again.
	`CREATE TABLE removed_titles (
		type TEXT NOT NULL,
		tmdb_id INTEGER NOT NULL,
		PRIMARY KEY (type, tmdb_id)
	);`,
	// The files of a season that went to the library before the rest was in.
	`ALTER TABLE downloads ADD COLUMN arrived TEXT NOT NULL DEFAULT '[]';`,
	// Whether better versions may replace what came in with a download, and what
	// a title has of its own for that. What was there before this is left alone.
	`ALTER TABLE downloads ADD COLUMN upgradable INTEGER NOT NULL DEFAULT 0;
	 ALTER TABLE media ADD COLUMN upgrades TEXT NOT NULL DEFAULT '';`,
	// Whether a subtitle was edited, and not only cleaned.
	`ALTER TABLE subtitle_originals ADD COLUMN edited INTEGER NOT NULL DEFAULT 0;`,
	// Quality per season and per episode. Seasons have no row of their own.
	`ALTER TABLE episodes ADD COLUMN resolutions TEXT NOT NULL DEFAULT '[]';
	CREATE TABLE season_quality (
		media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,
		season INTEGER NOT NULL,
		resolutions TEXT NOT NULL,
		PRIMARY KEY (media_id, season)
	);`,
}

// perHour turns a size limit in the settings into one per hour.
func perHour(key string, hours float64) string {
	return fmt.Sprintf(`UPDATE settings SET data = json_remove(json_set(data, '$.profile.%[1]sPerHour',
		CASE WHEN json_extract(data, '$.profile.%[1]s') <= 0 THEN 0
			ELSE MAX(50, CAST(ROUND(json_extract(data, '$.profile.%[1]s') / %.2[2]f / 50) AS INTEGER) * 50) END), '$.profile.%[1]s')
		WHERE json_extract(data, '$.profile.%[1]s') IS NOT NULL;
	`, key, hours)
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return err
	}
	var v int
	err := s.db.QueryRow(`SELECT version FROM schema_version`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := s.db.Exec(`INSERT INTO schema_version VALUES (0)`); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(`UPDATE schema_version SET version = ?`, i+1); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ---- settings ----

// Settings returns stored settings, or def (stored) on first start.
func (s *Store) Settings(ctx context.Context, def config.Settings) (config.Settings, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM settings WHERE id = 1`).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return def, s.SaveSettings(ctx, def)
	}
	if err != nil {
		return def, err
	}
	out := def // unknown/new fields keep their defaults
	if err := json.Unmarshal([]byte(data), &out); err != nil {
		return def, err
	}
	return out, nil
}

func (s *Store) SaveSettings(ctx context.Context, st config.Settings) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (id, data) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET data = excluded.data`, string(b))
	return err
}

// ---- media ----

type Media struct {
	ID            int64  `json:"id"`
	Type          string `json:"type"`
	TMDBID        int64  `json:"tmdbId"`
	IMDBID        string `json:"imdbId"`
	TVDBID        int64  `json:"tvdbId"`
	Title         string `json:"title"`
	OriginalTitle string `json:"originalTitle"`
	// OriginalLanguage is an ISO 639-1 code, "" when it isn't known yet.
	OriginalLanguage string     `json:"originalLanguage"`
	Runtime          int        `json:"runtime"` // of a movie, in minutes; 0 when unknown
	Year             int        `json:"year"`
	Overview         string     `json:"overview"`
	PosterPath       string     `json:"posterPath"`
	BackdropPath     string     `json:"backdropPath"`
	ReleaseDate      string     `json:"releaseDate"`
	Monitored        bool       `json:"monitored"`
	HasFile          bool       `json:"hasFile"`
	JellyfinID       string     `json:"jellyfinId"`
	AddedAt          time.Time  `json:"addedAt"`
	LastSearchAt     *time.Time `json:"lastSearchAt"`
	// Resolutions this title is wanted in, best first; empty follows the
	// quality settings.
	Resolutions []string `json:"resolutions"`
	// Upgrades is whether better versions replace its files: "on", also those
	// it has already, "off", or empty to follow the settings.
	Upgrades string `json:"upgrades"`
	// NewEpisodes says which episodes that appear later are monitored too.
	NewEpisodes string `json:"newEpisodes"`
	// AltTitles are other titles in English-speaking countries and where it is
	// from, and AltTitlesAt is when TMDB was asked for them.
	AltTitles   []string   `json:"-"`
	AltTitlesAt *time.Time `json:"-"`
}

// Values of Media.NewEpisodes. New episodes of a monitored season always are.
const (
	NewNone     = "none"
	NewSeasons  = "seasons"  // new seasons
	NewEpisodes = "episodes" // new seasons, and new episodes of the latest one
)

const mediaCols = `id, type, tmdb_id, imdb_id, tvdb_id, title, original_title, year, overview,
	poster_path, backdrop_path, release_date, monitored, has_file, jellyfin_id, added_at, last_search_at,
	resolutions, new_episodes, original_language, runtime, alt_titles, alt_titles_at, upgrades`

type scanner interface{ Scan(...any) error }

func scanMedia(r scanner) (Media, error) {
	var m Media
	var last, altAt sql.NullTime
	var resolutions, alt string
	err := r.Scan(&m.ID, &m.Type, &m.TMDBID, &m.IMDBID, &m.TVDBID, &m.Title, &m.OriginalTitle, &m.Year,
		&m.Overview, &m.PosterPath, &m.BackdropPath, &m.ReleaseDate, &m.Monitored, &m.HasFile,
		&m.JellyfinID, &m.AddedAt, &last, &resolutions, &m.NewEpisodes, &m.OriginalLanguage, &m.Runtime, &alt, &altAt, &m.Upgrades)
	_ = json.Unmarshal([]byte(alt), &m.AltTitles)
	if altAt.Valid {
		m.AltTitlesAt = &altAt.Time
	}
	_ = json.Unmarshal([]byte(resolutions), &m.Resolutions)
	m.Resolutions = nonNil(m.Resolutions)
	if last.Valid {
		m.LastSearchAt = &last.Time
	}
	return m, err
}

// UpsertMedia inserts m or refreshes its metadata; it returns the row id.
// Monitoring and file state of an existing row are left alone. A title that was
// removed is no longer kept out.
func (s *Store) UpsertMedia(ctx context.Context, m *Media) error {
	if m.AddedAt.IsZero() {
		m.AddedAt = time.Now().UTC()
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM removed_titles WHERE type = ? AND tmdb_id = ?`, m.Type, m.TMDBID); err != nil {
		return err
	}
	err := s.db.QueryRowContext(ctx, `INSERT INTO media (id, type, tmdb_id, imdb_id, tvdb_id, title, original_title,
		year, overview, poster_path, backdrop_path, release_date, monitored, has_file, jellyfin_id, added_at, original_language, runtime)
		VALUES ((SELECT MAX(COALESCE((SELECT MAX(id) FROM media), 0), last) + 1 FROM media_ids),
			?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(type, tmdb_id) DO UPDATE SET imdb_id = excluded.imdb_id, tvdb_id = excluded.tvdb_id,
			title = excluded.title, original_title = excluded.original_title, year = excluded.year,
			overview = excluded.overview, poster_path = excluded.poster_path,
			backdrop_path = excluded.backdrop_path, release_date = excluded.release_date,
			original_language = CASE WHEN excluded.original_language = '' THEN original_language ELSE excluded.original_language END,
			runtime = CASE WHEN excluded.runtime = 0 THEN runtime ELSE excluded.runtime END
		RETURNING id`,
		m.Type, m.TMDBID, m.IMDBID, m.TVDBID, m.Title, m.OriginalTitle, m.Year, m.Overview, m.PosterPath,
		m.BackdropPath, m.ReleaseDate, m.Monitored, m.HasFile, m.JellyfinID, m.AddedAt, m.OriginalLanguage, m.Runtime).Scan(&m.ID)
	return err
}

func (s *Store) Media(ctx context.Context, id int64) (Media, error) {
	m, err := scanMedia(s.db.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM media WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

func (s *Store) MediaByTMDB(ctx context.Context, typ string, tmdbID int64) (Media, error) {
	m, err := scanMedia(s.db.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM media WHERE type = ? AND tmdb_id = ?`, typ, tmdbID))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

func (s *Store) ListMedia(ctx context.Context) ([]Media, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mediaCols+` FROM media ORDER BY added_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Media{}
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) SetMonitored(ctx context.Context, id int64, monitored bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET monitored = ? WHERE id = ?`, monitored, id)
	return err
}

// SetUpgrades sets whether better versions replace the files of one title, see
// Media.Upgrades. It is looked at anew soon.
func (s *Store) SetUpgrades(ctx context.Context, id int64, upgrades string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET upgrades = ?, upgrade_checked_at = NULL WHERE id = ?`, upgrades, id)
	return err
}

// SetResolutions sets the quality of one title; empty follows the settings.
func (s *Store) SetResolutions(ctx context.Context, id int64, resolutions []string) error {
	b, _ := json.Marshal(nonNil(resolutions))
	_, err := s.db.ExecContext(ctx, `UPDATE media SET resolutions = ? WHERE id = ?`, string(b), id)
	return err
}

func (s *Store) SetOriginalLanguage(ctx context.Context, id int64, lang string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET original_language = ? WHERE id = ?`, lang, id)
	return err
}

// SetRuntime keeps the running time of a movie, in minutes.
func (s *Store) SetRuntime(ctx context.Context, id int64, minutes int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET runtime = ? WHERE id = ?`, minutes, id)
	return err
}

// SetAltTitles keeps the other titles that TMDB has now.
func (s *Store) SetAltTitles(ctx context.Context, id int64, titles []string, at time.Time) error {
	b, _ := json.Marshal(nonNil(titles))
	_, err := s.db.ExecContext(ctx, `UPDATE media SET alt_titles = ?, alt_titles_at = ? WHERE id = ?`, string(b), at.UTC(), id)
	return err
}

func (s *Store) SetMediaFile(ctx context.Context, id int64, hasFile bool, jellyfinID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET has_file = ?, jellyfin_id = CASE WHEN ? = '' THEN jellyfin_id ELSE ? END WHERE id = ?`,
		hasFile, jellyfinID, jellyfinID, id)
	return err
}

func (s *Store) SetJellyfinID(ctx context.Context, id int64, jellyfinID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET jellyfin_id = ? WHERE id = ?`, jellyfinID, id)
	return err
}

func (s *Store) TouchSearched(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET last_search_at = ? WHERE id = ?`, time.Now().UTC(), id)
	return err
}

// KeepOut has a Jellyfin sync leave a title out until it is added again.
func (s *Store) KeepOut(ctx context.Context, typ string, tmdbID int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO removed_titles (type, tmdb_id) VALUES (?,?) ON CONFLICT DO NOTHING`, typ, tmdbID)
	return err
}

// KeptOut tells whether a title was removed and not added since.
func (s *Store) KeptOut(ctx context.Context, typ string, tmdbID int64) (bool, error) {
	var out bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM removed_titles WHERE type = ? AND tmdb_id = ?)`, typ, tmdbID).Scan(&out)
	return out, err
}

// DeleteMedia removes a title. Its requests stay, and the open ones are
// withdrawn by whoever removed it.
func (s *Store) DeleteMedia(ctx context.Context, id int64, by string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE requests SET status = 'withdrawn', decided_by = ?
		WHERE media_id = ? AND status IN ('pending','approved')`, by, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE requests SET media_id = 0, type = m.type, tmdb_id = m.tmdb_id,
		title = m.title, year = m.year, poster_path = m.poster_path
		FROM media m WHERE m.id = requests.media_id AND m.id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM media WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- episodes ----

type Episode struct {
	ID        int64  `json:"id"`
	MediaID   int64  `json:"mediaId"`
	Season    int    `json:"season"`
	Episode   int    `json:"episode"`
	Title     string `json:"title"`
	AirDate   string `json:"airDate"`
	Monitored bool   `json:"monitored"`
	HasFile   bool   `json:"hasFile"`
	Runtime   int    `json:"runtime"` // minutes, 0 when unknown
	// Resolutions this episode is wanted in, best first; empty follows its season.
	Resolutions []string `json:"resolutions"`
}

// UpsertEpisode refreshes metadata; monitored is only set on insert.
func (s *Store) UpsertEpisode(ctx context.Context, e *Episode) error {
	return s.db.QueryRowContext(ctx, `INSERT INTO episodes (media_id, season, episode, title, air_date, monitored, has_file, runtime)
		VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(media_id, season, episode) DO UPDATE SET title = excluded.title, air_date = excluded.air_date,
			runtime = CASE WHEN excluded.runtime = 0 THEN runtime ELSE excluded.runtime END
		RETURNING id`, e.MediaID, e.Season, e.Episode, e.Title, e.AirDate, e.Monitored, e.HasFile, e.Runtime).Scan(&e.ID)
}

func (s *Store) Episodes(ctx context.Context, mediaID int64) ([]Episode, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, media_id, season, episode, title, air_date, monitored, has_file, runtime, resolutions
		FROM episodes WHERE media_id = ? ORDER BY season, episode`, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Episode{}
	for rows.Next() {
		var e Episode
		var resolutions string
		if err := rows.Scan(&e.ID, &e.MediaID, &e.Season, &e.Episode, &e.Title, &e.AirDate, &e.Monitored, &e.HasFile, &e.Runtime, &resolutions); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(resolutions), &e.Resolutions)
		e.Resolutions = nonNil(e.Resolutions)
		out = append(out, e)
	}
	return out, rows.Err()
}

// SeasonResolutions is the quality of the seasons that have one of their own.
// The others follow the series.
func (s *Store) SeasonResolutions(ctx context.Context, mediaID int64) (map[int][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT season, resolutions FROM season_quality WHERE media_id = ?`, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int][]string{}
	for rows.Next() {
		var season int
		var data string
		var list []string
		if err := rows.Scan(&season, &data); err != nil {
			return nil, err
		}
		if _ = json.Unmarshal([]byte(data), &list); len(list) > 0 {
			out[season] = list
		}
	}
	return out, rows.Err()
}

// SetSeasonResolutions sets the quality of one season; empty follows the
// series. Episodes with a quality of their own keep it. It returns ErrNotFound
// when the season has no episodes.
func (s *Store) SetSeasonResolutions(ctx context.Context, mediaID int64, season int, resolutions []string) error {
	var known bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM episodes WHERE media_id = ? AND season = ?)`, mediaID, season).Scan(&known); err != nil {
		return err
	}
	if !known {
		return ErrNotFound
	}
	if len(resolutions) == 0 {
		_, err := s.db.ExecContext(ctx, `DELETE FROM season_quality WHERE media_id = ? AND season = ?`, mediaID, season)
		return err
	}
	b, _ := json.Marshal(resolutions)
	_, err := s.db.ExecContext(ctx, `INSERT INTO season_quality (media_id, season, resolutions) VALUES (?,?,?)
		ON CONFLICT(media_id, season) DO UPDATE SET resolutions = excluded.resolutions`, mediaID, season, string(b))
	return err
}

// SetEpisodeResolutions sets the quality of one episode of a title, by its id;
// empty follows its season.
func (s *Store) SetEpisodeResolutions(ctx context.Context, mediaID, id int64, resolutions []string) error {
	b, _ := json.Marshal(nonNil(resolutions))
	res, err := s.db.ExecContext(ctx, `UPDATE episodes SET resolutions = ? WHERE id = ? AND media_id = ?`, string(b), id, mediaID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// MonitorSeasons marks every episode of the given seasons as monitored.
func (s *Store) MonitorSeasons(ctx context.Context, mediaID int64, seasons []int) error {
	for _, sn := range seasons {
		if _, err := s.db.ExecContext(ctx, `UPDATE episodes SET monitored = 1 WHERE media_id = ? AND season = ?`, mediaID, sn); err != nil {
			return err
		}
	}
	return nil
}

// SetSeasonMonitored switches monitoring of a whole season on or off. It
// returns ErrNotFound when the season has no episodes.
func (s *Store) SetSeasonMonitored(ctx context.Context, mediaID int64, season int, monitored bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE episodes SET monitored = ? WHERE media_id = ? AND season = ?`, monitored, mediaID, season)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	if monitored {
		return nil
	}
	// Without the latest season, its new episodes aren't wanted either.
	_, err = s.db.ExecContext(ctx, `UPDATE media SET new_episodes = 'seasons' WHERE id = ? AND new_episodes = 'episodes'
		AND ? = (SELECT MAX(season) FROM episodes WHERE media_id = media.id)`, mediaID, season)
	return err
}

// MonitorEpisodes switches a series on for these episodes and for the new
// ones follow names. With replace nothing else of it stays monitored;
// without, this only adds to what is.
func (s *Store) MonitorEpisodes(ctx context.Context, mediaID int64, ids []int64, follow string, replace bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if replace {
		if _, err := tx.ExecContext(ctx, `UPDATE episodes SET monitored = 0 WHERE media_id = ?`, mediaID); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(ids) // null matches nothing
	if _, err := tx.ExecContext(ctx, `UPDATE episodes SET monitored = 1 WHERE media_id = ? AND id IN (SELECT value FROM json_each(?))`,
		mediaID, string(b)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE media SET monitored = 1,
		new_episodes = CASE WHEN ? OR ? = 'episodes' THEN ? ELSE new_episodes END WHERE id = ?`,
		replace, follow, follow, mediaID); err != nil {
		return err
	}
	return tx.Commit()
}

// UnmonitorEpisodes switches monitoring of these episodes off, whatever the
// rest of their series does.
func (s *Store) UnmonitorEpisodes(ctx context.Context, ids []int64) error {
	b, _ := json.Marshal(ids) // null matches nothing
	_, err := s.db.ExecContext(ctx, `UPDATE episodes SET monitored = 0 WHERE id IN (SELECT value FROM json_each(?))`, string(b))
	return err
}

// SetNewEpisodes sets which episodes that appear later are monitored.
func (s *Store) SetNewEpisodes(ctx context.Context, mediaID int64, follow string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET new_episodes = ? WHERE id = ?`, follow, mediaID)
	return err
}

// SetEpisodeMonitored switches monitoring of one episode on or off.
func (s *Store) SetEpisodeMonitored(ctx context.Context, id int64, monitored bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE episodes SET monitored = ? WHERE id = ?`, monitored, id)
	return err
}

func (s *Store) SetEpisodeFile(ctx context.Context, mediaID int64, season, episode int, hasFile bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE episodes SET has_file = ? WHERE media_id = ? AND season = ? AND episode = ?`,
		hasFile, mediaID, season, episode)
	return err
}

// ---- requests ----

const (
	RequestPending   = "pending"
	RequestApproved  = "approved"
	RequestDeclined  = "declined"
	RequestWithdrawn = "withdrawn"
)

type Request struct {
	ID          int64     `json:"id"`
	MediaID     int64     `json:"mediaId"`
	Seasons     []int     `json:"seasons"`
	Monitor     string    `json:"monitor"` // of a series without seasons: all, future, ...
	RequestedBy string    `json:"requestedBy"`
	UserID      string    `json:"userId"`
	Status      string    `json:"status"`
	DecidedBy   string    `json:"decidedBy"`
	Reason      string    `json:"reason"` // why it was declined, if they said
	CreatedAt   time.Time `json:"createdAt"`

	// Removed is what the request was for once that left the library.
	// MediaID is 0 then.
	Removed *Media `json:"-"`
}

func (s *Store) AddRequest(ctx context.Context, r *Request) error {
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	if r.Seasons == nil {
		r.Seasons = []int{}
	}
	if r.Status == "" {
		r.Status = RequestApproved
	}
	b, _ := json.Marshal(r.Seasons)
	return s.db.QueryRowContext(ctx, `INSERT INTO requests (media_id, seasons, monitor, requested_by, user_id, status, decided_by, created_at)
		VALUES (?,?,?,?,?,?,?,?) RETURNING id`,
		r.MediaID, string(b), r.Monitor, r.RequestedBy, r.UserID, r.Status, r.DecidedBy, r.CreatedAt).Scan(&r.ID)
}

const requestCols = `id, media_id, seasons, monitor, requested_by, user_id, status, decided_by, reason, created_at,
	type, tmdb_id, title, year, poster_path`

func scanRequest(sc scanner) (Request, error) {
	var r Request
	var seasons string
	var m Media
	if err := sc.Scan(&r.ID, &r.MediaID, &seasons, &r.Monitor, &r.RequestedBy, &r.UserID, &r.Status, &r.DecidedBy, &r.Reason, &r.CreatedAt,
		&m.Type, &m.TMDBID, &m.Title, &m.Year, &m.PosterPath); err != nil {
		return r, err
	}
	if r.MediaID == 0 {
		r.Removed = &m
	}
	_ = json.Unmarshal([]byte(seasons), &r.Seasons)
	if r.Seasons == nil {
		r.Seasons = []int{}
	}
	return r, nil
}

func (s *Store) Request(ctx context.Context, id int64) (Request, error) {
	r, err := scanRequest(s.db.QueryRowContext(ctx, `SELECT `+requestCols+` FROM requests WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// Requests lists requests newest first; userID and status filter when set.
func (s *Store) Requests(ctx context.Context, userID, status string, limit int) ([]Request, error) {
	q := `SELECT ` + requestCols + ` FROM requests WHERE 1=1`
	var args []any
	if userID != "" {
		q += ` AND user_id = ?`
		args = append(args, userID)
	}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	if limit <= 0 {
		limit = 200
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	return s.requests(ctx, q, args...)
}

// MediaRequests lists the requests for one title with a status.
func (s *Store) MediaRequests(ctx context.Context, mediaID int64, status string) ([]Request, error) {
	return s.requests(ctx, `SELECT `+requestCols+` FROM requests WHERE media_id = ? AND status = ? ORDER BY id`, mediaID, status)
}

func (s *Store) requests(ctx context.Context, q string, args ...any) ([]Request, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Request{}
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// HasRequest reports whether a user has a request for a title that was not
// declined or withdrawn. For season > 0 the request has to include that season, or name none.
func (s *Store) HasRequest(ctx context.Context, mediaID int64, userID string, season int) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM requests WHERE media_id = ? AND user_id = ? AND status NOT IN ('declined','withdrawn')
		AND (? = 0 OR (seasons = '[]' AND monitor IN ('','all')) OR EXISTS (SELECT 1 FROM json_each(seasons) WHERE value = ?))`,
		mediaID, userID, season, season).Scan(&n)
	return n > 0, err
}

func (s *Store) SetRequestStatus(ctx context.Context, id int64, status, by string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE requests SET status = ?, decided_by = ? WHERE id = ?`, status, by, id)
	return err
}

// DeclineRequest is SetRequestStatus with an optional reason for who asked.
func (s *Store) DeclineRequest(ctx context.Context, id int64, by, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE requests SET status = 'declined', decided_by = ?, reason = ? WHERE id = ?`, by, reason, id)
	return err
}

// CountRequestsSince counts a user's requests since t (for limits). Withdrawn
// ones count, or withdrawing would get around the limit.
func (s *Store) CountRequestsSince(ctx context.Context, userID string, t time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM requests WHERE user_id = ? AND created_at >= ?`, userID, t).Scan(&n)
	return n, err
}

// ---- users and sessions ----

// Permissions a user can have. PermAdmin implies all others.
const (
	PermAdmin           = "admin"
	PermRequest         = "request"
	PermAutoApprove     = "auto_approve"
	PermManageRequests  = "manage_requests"
	PermManageLibrary   = "manage_library"
	PermManageDownloads = "manage_downloads"
	PermManageSettings  = "manage_settings"
	PermManageUsers     = "manage_users"
	PermWatch           = "watch"  // play in the browser
	PermCast            = "cast"   // play on a TV
	PermStream          = "stream" // play a torrent while it comes in
)

// AllPermissions in display order.
var AllPermissions = []string{PermAdmin, PermWatch, PermCast, PermStream, PermRequest, PermAutoApprove, PermManageRequests, PermManageLibrary,
	PermManageDownloads, PermManageSettings, PermManageUsers}

// User is a Jellyfin account known to seer (or "local", the fallback
// admin login).
type User struct {
	ID            string     `json:"id"` // Jellyfin user id
	Name          string     `json:"name"`
	Admin         bool       `json:"admin"`         // effective: Jellyfin admin or the admin permission
	JellyfinAdmin bool       `json:"jellyfinAdmin"` // administrator in Jellyfin
	Disabled      bool       `json:"disabled"`      // disabled in Jellyfin
	Gone          bool       `json:"gone"`          // no longer exists in Jellyfin
	Permissions   []string   `json:"permissions"`
	Email         string     `json:"email"`
	NotifyEvents  []string   `json:"notifyEvents"`
	NotifyAll     bool       `json:"notifyAll"` // also mail about everyone's items, not only own requests
	AutoApprove   bool       `json:"autoApprove"`
	CreatedAt     time.Time  `json:"createdAt"`
	LastSeen      *time.Time `json:"lastSeen"`
}

// Can reports whether the user has a permission.
func (u User) Can(p string) bool {
	if u.Admin {
		return true
	}
	for _, x := range u.Permissions {
		if x == p || x == PermAdmin {
			return true
		}
	}
	return false
}

const userCols = `id, name, jellyfin_admin, disabled, gone, permissions, email, notify_events, notify_all, created_at, last_seen`

func scanUser(sc scanner) (User, error) {
	var u User
	var last sql.NullTime
	var perms, events string
	err := sc.Scan(&u.ID, &u.Name, &u.JellyfinAdmin, &u.Disabled, &u.Gone, &perms, &u.Email, &events, &u.NotifyAll, &u.CreatedAt, &last)
	if last.Valid {
		u.LastSeen = &last.Time
	}
	_ = json.Unmarshal([]byte(perms), &u.Permissions)
	_ = json.Unmarshal([]byte(events), &u.NotifyEvents)
	if u.Permissions == nil {
		u.Permissions = []string{}
	}
	if u.NotifyEvents == nil {
		u.NotifyEvents = []string{}
	}
	u.Admin = u.JellyfinAdmin || slicesContains(u.Permissions, PermAdmin)
	u.AutoApprove = u.Can(PermAutoApprove)
	return u, err
}

func slicesContains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// UpsertUser records a Jellyfin account (at sign-in or import). Name, admin
// and disabled come from Jellyfin; a new user gets the given permissions,
// an existing one keeps theirs. seen marks a sign-in.
func (s *Store) UpsertUser(ctx context.Context, u User, seen bool) (User, error) {
	now := time.Now().UTC()
	perms, _ := json.Marshal(nonNil(u.Permissions))
	var last any
	if seen {
		last = now
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (id, name, admin, jellyfin_admin, disabled, permissions, created_at, last_seen)
		VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, admin = excluded.admin, jellyfin_admin = excluded.jellyfin_admin,
			disabled = excluded.disabled, gone = 0, last_seen = COALESCE(excluded.last_seen, users.last_seen)`,
		u.ID, u.Name, u.JellyfinAdmin, u.JellyfinAdmin, u.Disabled, string(perms), now, last)
	if err != nil {
		return u, err
	}
	return s.User(ctx, u.ID)
}

func nonNil(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

func (s *Store) User(ctx context.Context, id string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY gone, jellyfin_admin DESC, lower(name)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// MarkGone flags users that no longer exist in Jellyfin (everyone except
// keep and the local login) and ends their sessions.
func (s *Store) MarkGone(ctx context.Context, keep []string) (int, error) {
	q := `UPDATE users SET gone = 1 WHERE id != 'local' AND gone = 0`
	args := []any{}
	if len(keep) > 0 {
		q += ` AND id NOT IN (?` + strings.Repeat(`, ?`, len(keep)-1) + `)`
		for _, k := range keep {
			args = append(args, k)
		}
	}
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	for _, table := range []string{"sessions", "mcp_connections"} {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE user_id IN (SELECT id FROM users WHERE gone = 1 OR disabled = 1)`); err != nil {
			return int(n), err
		}
	}
	return int(n), nil
}

// DeleteUser forgets a user, their sessions, their devices and what they hid;
// their requests stay.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id = ?`, id); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM mcp_connections WHERE user_id = ?`, id); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM hidden_titles WHERE user_id = ?`, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	return err
}

func (s *Store) SetPermissions(ctx context.Context, id string, perms []string) error {
	b, _ := json.Marshal(nonNil(perms))
	_, err := s.db.ExecContext(ctx, `UPDATE users SET permissions = ?, auto_approve = ? WHERE id = ?`,
		string(b), slicesContains(perms, PermAutoApprove), id)
	return err
}

// UserPrefs are the settings a user changes for themselves.
type UserPrefs struct {
	Email        string   `json:"email"`
	NotifyEvents []string `json:"notifyEvents"`
	NotifyAll    bool     `json:"notifyAll"`
}

func (s *Store) SetUserPrefs(ctx context.Context, id string, p UserPrefs) error {
	b, _ := json.Marshal(nonNil(p.NotifyEvents))
	_, err := s.db.ExecContext(ctx, `UPDATE users SET email = ?, notify_events = ?, notify_all = ? WHERE id = ?`,
		p.Email, string(b), p.NotifyAll, id)
	return err
}

// Requesters returns the users who requested a media item (not declined or withdrawn).
func (s *Store) Requesters(ctx context.Context, mediaID int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT user_id FROM requests WHERE media_id = ? AND status NOT IN ('declined','withdrawn')`, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// RequesterEmails returns the email addresses of users who requested a
// media item (and weren't declined or withdrawn).
func (s *Store) RequesterEmails(ctx context.Context, mediaID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT u.email FROM requests r JOIN users u ON u.id = r.user_id
		WHERE r.media_id = ? AND r.status NOT IN ('declined','withdrawn') AND u.email != ''`, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) CreateSession(ctx context.Context, token, userID string, expires time.Time) error {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires < ?`, time.Now().UTC())
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token, user_id, expires) VALUES (?,?,?)`, token, userID, expires.UTC())
	return err
}

// SessionUser returns the user of a live session.
func (s *Store) SessionUser(ctx context.Context, token string) (User, error) {
	var userID string
	err := s.db.QueryRowContext(ctx, `SELECT s.user_id FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token = ? AND s.expires > ? AND u.disabled = 0 AND u.gone = 0`, token, time.Now().UTC()).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return s.User(ctx, userID)
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, token)
	return err
}

// ---- downloads ----

const (
	DownloadQueued      = "queued"
	DownloadDownloading = "downloading"
	DownloadCompleted   = "completed"
	DownloadFailed      = "failed"
	DownloadImported    = "imported"
	DownloadRemoved     = "removed"
)

type Download struct {
	ID          int64     `json:"id"`
	MediaID     int64     `json:"mediaId"`
	Season      *int      `json:"season"`
	Episodes    []int     `json:"episodes"`
	Title       string    `json:"title"`
	Indexer     string    `json:"indexer"`
	InfoHash    string    `json:"infoHash"`
	Size        int64     `json:"size"`
	Resolution  string    `json:"resolution"`
	Score       int       `json:"score"`
	Status      string    `json:"status"`
	Progress    float64   `json:"progress"`
	ETA         int64     `json:"eta"`
	SavePath    string    `json:"savePath"`
	ContentPath string    `json:"contentPath"`
	Error       string    `json:"error"`
	AddedAt     time.Time `json:"addedAt"`
	UpdatedAt   time.Time `json:"updatedAt"`

	// Health tracking (content check and stall strikes).
	FilesChecked    bool       `json:"filesChecked"`
	Strikes         int        `json:"strikes"`
	StrikeProgress  float64    `json:"-"`
	StrikeCheckedAt *time.Time `json:"-"`
	// ClientHash is the id qBittorrent uses when it differs from InfoHash
	// (hybrid v1+v2 torrents).
	ClientHash string `json:"clientHash,omitempty"`
	// Upgrade means it replaces files that are already in the library.
	Upgrade bool `json:"upgrade"`
	// Upgradable means that a better version may replace its files later on:
	// seer picked it by itself, while upgrades were on.
	Upgradable bool `json:"-"`
	// Files says which episodes the files hold, when someone chose that. Files
	// that are not in it are not used. Without it their names tell.
	Files []DownloadFile `json:"-"`
	// Arrived are the videos, as qBittorrent names them, that are in the
	// library while the rest still downloads.
	Arrived []string `json:"-"`
}

// DownloadFile is a video of a download with its episodes.
type DownloadFile struct {
	Name     string `json:"name"` // as qBittorrent has it
	Season   int    `json:"season"`
	Episodes []int  `json:"episodes"`
}

// QbitID is the hash to use in qBittorrent API calls.
func (d Download) QbitID() string {
	if d.ClientHash != "" {
		return d.ClientHash
	}
	return d.InfoHash
}

const downloadCols = `id, media_id, season, episodes, title, indexer, info_hash, size, resolution, score, status,
	progress, eta, save_path, content_path, error, added_at, updated_at, files_checked, strikes, strike_progress,
	strike_checked_at, client_hash, upgrade, file_map, arrived, upgradable`

func scanDownload(r scanner) (Download, error) {
	var d Download
	var season sql.NullInt64
	var eps, files, arrived string
	var checked sql.NullTime
	err := r.Scan(&d.ID, &d.MediaID, &season, &eps, &d.Title, &d.Indexer, &d.InfoHash, &d.Size, &d.Resolution,
		&d.Score, &d.Status, &d.Progress, &d.ETA, &d.SavePath, &d.ContentPath, &d.Error, &d.AddedAt, &d.UpdatedAt,
		&d.FilesChecked, &d.Strikes, &d.StrikeProgress, &checked, &d.ClientHash, &d.Upgrade, &files, &arrived, &d.Upgradable)
	if checked.Valid {
		d.StrikeCheckedAt = &checked.Time
	}
	if season.Valid {
		v := int(season.Int64)
		d.Season = &v
	}
	_ = json.Unmarshal([]byte(files), &d.Files)
	_ = json.Unmarshal([]byte(arrived), &d.Arrived)
	_ = json.Unmarshal([]byte(eps), &d.Episodes)
	if d.Episodes == nil {
		d.Episodes = []int{}
	}
	return d, err
}

func (s *Store) AddDownload(ctx context.Context, d *Download) error {
	now := time.Now().UTC()
	d.AddedAt, d.UpdatedAt = now, now
	if d.Episodes == nil {
		d.Episodes = []int{}
	}
	eps, _ := json.Marshal(d.Episodes)
	return s.db.QueryRowContext(ctx, `INSERT INTO downloads (media_id, season, episodes, title, indexer, info_hash, size,
		resolution, score, status, save_path, added_at, updated_at, upgrade, upgradable) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id`,
		d.MediaID, d.Season, string(eps), d.Title, d.Indexer, d.InfoHash, d.Size, d.Resolution, d.Score, d.Status,
		d.SavePath, d.AddedAt, d.UpdatedAt, d.Upgrade, d.Upgradable).Scan(&d.ID)
}

func (s *Store) UpdateDownload(ctx context.Context, d *Download) error {
	d.UpdatedAt = time.Now().UTC()
	if d.Arrived == nil {
		d.Arrived = []string{}
	}
	arrived, _ := json.Marshal(d.Arrived)
	_, err := s.db.ExecContext(ctx, `UPDATE downloads SET status = ?, progress = ?, eta = ?, save_path = ?,
		content_path = ?, error = ?, updated_at = ?, files_checked = ?, strikes = ?, strike_progress = ?,
		strike_checked_at = ?, client_hash = ?, arrived = ? WHERE id = ?`,
		d.Status, d.Progress, d.ETA, d.SavePath, d.ContentPath, d.Error, d.UpdatedAt, d.FilesChecked, d.Strikes,
		d.StrikeProgress, d.StrikeCheckedAt, d.ClientHash, string(arrived), d.ID)
	return err
}

// MoveDownload stores what a download is for, with a clean slate for its
// import.
func (s *Store) MoveDownload(ctx context.Context, d *Download) error {
	d.Error, d.Strikes, d.StrikeCheckedAt, d.Arrived = "", 0, nil, nil
	d.UpdatedAt = time.Now().UTC()
	if d.Episodes == nil {
		d.Episodes = []int{}
	}
	eps, _ := json.Marshal(d.Episodes)
	files, _ := json.Marshal(d.Files)
	_, err := s.db.ExecContext(ctx, `UPDATE downloads SET media_id = ?, season = ?, episodes = ?, upgrade = ?, file_map = ?,
		arrived = '[]', error = '', strikes = 0, strike_checked_at = NULL, updated_at = ? WHERE id = ?`,
		d.MediaID, d.Season, string(eps), d.Upgrade, string(files), d.UpdatedAt, d.ID)
	return err
}

func (s *Store) Download(ctx context.Context, id int64) (Download, error) {
	d, err := scanDownload(s.db.QueryRowContext(ctx, `SELECT `+downloadCols+` FROM downloads WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// Downloads lists downloads, optionally filtered by media id (0 = all) and
// statuses (none = all), newest first.
func (s *Store) Downloads(ctx context.Context, mediaID int64, statuses ...string) ([]Download, error) {
	q := `SELECT ` + downloadCols + ` FROM downloads WHERE 1=1`
	var args []any
	if mediaID != 0 {
		q += ` AND media_id = ?`
		args = append(args, mediaID)
	}
	if len(statuses) > 0 {
		q += ` AND status IN (?` + repeat(",?", len(statuses)-1) + `)`
		for _, st := range statuses {
			args = append(args, st)
		}
	}
	return s.queryDownloads(ctx, q+` ORDER BY added_at DESC, id DESC LIMIT 500`, args...)
}

func (s *Store) queryDownloads(ctx context.Context, q string, args ...any) ([]Download, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Download{}
	for rows.Next() {
		d, err := scanDownload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DownloadsOf lists every download of these titles, newest first.
func (s *Store) DownloadsOf(ctx context.Context, mediaIDs []int64) ([]Download, error) {
	ids, _ := json.Marshal(mediaIDs)
	return s.queryDownloads(ctx, `SELECT `+downloadCols+` FROM downloads
		WHERE media_id IN (SELECT value FROM json_each(?)) ORDER BY added_at DESC, id DESC`, string(ids))
}

// FailedDownloads lists the failed downloads nobody dismissed, newest first.
func (s *Store) FailedDownloads(ctx context.Context) ([]Download, error) {
	return s.queryDownloads(ctx, `SELECT `+downloadCols+` FROM downloads
		WHERE status = ? AND NOT dismissed ORDER BY added_at DESC, id DESC`, DownloadFailed)
}

// DismissDownloads marks failed downloads as seen.
func (s *Store) DismissDownloads(ctx context.Context, ids []int64) error {
	b, _ := json.Marshal(ids)
	_, err := s.db.ExecContext(ctx, `UPDATE downloads SET dismissed = 1 WHERE status = ? AND id IN (SELECT value FROM json_each(?))`,
		DownloadFailed, string(b))
	return err
}

// HasDownload reports whether a download with this hash was ever added.
func (s *Store) HasDownload(ctx context.Context, infoHash string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM downloads WHERE info_hash = ?`, infoHash).Scan(&n)
	return n > 0, err
}

// ---- blocklist ----

func (s *Store) Block(ctx context.Context, infoHash string, mediaID int64, title, reason string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO blocklist (info_hash, media_id, title, reason, created_at)
		VALUES (?,?,?,?,?)`, infoHash, mediaID, title, reason, time.Now().UTC())
	return err
}

func (s *Store) Blocked(ctx context.Context, infoHash string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blocklist WHERE info_hash = ?`, infoHash).Scan(&n)
	return n > 0, err
}

// BlockFor blocks a release for one title only. Another can still get it.
func (s *Store) BlockFor(ctx context.Context, infoHash string, mediaID int64, title, reason string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO wrong_releases (info_hash, media_id, title, reason, created_at)
		VALUES (?,?,?,?,?)`, infoHash, mediaID, title, reason, time.Now().UTC())
	return err
}

// BlockedFor reports whether a release is blocked for one title.
func (s *Store) BlockedFor(ctx context.Context, infoHash string, mediaID int64) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM wrong_releases WHERE info_hash = ? AND media_id = ?`, infoHash, mediaID).Scan(&n)
	return n > 0, err
}

// UnblockFor takes back BlockFor.
func (s *Store) UnblockFor(ctx context.Context, infoHash string, mediaID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM wrong_releases WHERE info_hash = ? AND media_id = ?`, infoHash, mediaID)
	return err
}

// BlockName blocks every release with this name. name is the normalised
// title, as release.Normalize returns it.
func (s *Store) BlockName(ctx context.Context, name string, mediaID int64, title, reason string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO blocked_names (name, media_id, title, reason, created_at)
		VALUES (?,?,?,?,?)`, name, mediaID, title, reason, time.Now().UTC())
	return err
}

func (s *Store) NameBlocked(ctx context.Context, name string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blocked_names WHERE name = ?`, name).Scan(&n)
	return n > 0, err
}

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

// ---- files ----

type File struct {
	ID         int64     `json:"id"`
	MediaID    int64     `json:"mediaId"`
	Season     *int      `json:"season"`
	Episode    *int      `json:"episode"`
	Path       string    `json:"path"`
	Size       int64     `json:"size"`
	Release    string    `json:"release"`
	Resolution string    `json:"resolution"`
	DownloadID *int64    `json:"downloadId"`
	AddedAt    time.Time `json:"addedAt"`
	// Subtitles maps a language to where it comes from: "embedded",
	// "sidecar", "downloaded", "cleaned", "edited" or "missing".
	Subtitles map[string]string `json:"subtitles"`
	// SubtitlesHI tells for each text track inside the video ("track:3")
	// whether it is for the hearing-impaired.
	SubtitlesHI   map[string]bool `json:"-"`
	SubsCheckedAt *time.Time      `json:"subsCheckedAt"`
	// Found is a file seer only knows from Jellyfin. It is there to manage by
	// hand: seer doesn't replace it or fetch subtitles for it by itself.
	Found bool `json:"found"`
}

const fileCols = `id, media_id, season, episode, path, size, release, resolution, download_id, added_at, subtitles, subtitles_hi, subs_checked_at, found`

func scanFile(r scanner) (File, error) {
	var f File
	var sn, ep, dl sql.NullInt64
	var subs, hi string
	var checked sql.NullTime
	if err := r.Scan(&f.ID, &f.MediaID, &sn, &ep, &f.Path, &f.Size, &f.Release, &f.Resolution, &dl, &f.AddedAt,
		&subs, &hi, &checked, &f.Found); err != nil {
		return f, err
	}
	if sn.Valid {
		v := int(sn.Int64)
		f.Season = &v
	}
	if ep.Valid {
		v := int(ep.Int64)
		f.Episode = &v
	}
	if dl.Valid {
		f.DownloadID = &dl.Int64
	}
	if checked.Valid {
		f.SubsCheckedAt = &checked.Time
	}
	_ = json.Unmarshal([]byte(subs), &f.Subtitles)
	if f.Subtitles == nil {
		f.Subtitles = map[string]string{}
	}
	_ = json.Unmarshal([]byte(hi), &f.SubtitlesHI)
	if f.SubtitlesHI == nil {
		f.SubtitlesHI = map[string]bool{}
	}
	return f, nil
}

func (s *Store) File(ctx context.Context, id int64) (File, error) {
	f, err := scanFile(s.db.QueryRowContext(ctx, `SELECT `+fileCols+` FROM files WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// FilesMissingSubs returns files that were never checked, or not for one of
// langs, and files with a missing language last checked before the given time.
func (s *Store) FilesMissingSubs(ctx context.Context, before time.Time, langs []string) ([]File, error) {
	q, args := `subs_checked_at IS NULL OR (subtitles LIKE '%"missing"%' AND subs_checked_at < ?)`, []any{before}
	for _, l := range langs {
		q += ` OR instr(subtitles, ?) = 0`
		args = append(args, `"`+l+`":`)
	}
	return s.queryFiles(ctx, `SELECT `+fileCols+` FROM files WHERE (`+q+`) ORDER BY added_at DESC LIMIT 200`, args...)
}

func (s *Store) SetFileSubtitles(ctx context.Context, id int64, subs map[string]string) error {
	b, _ := json.Marshal(subs)
	_, err := s.db.ExecContext(ctx, `UPDATE files SET subtitles = ?, subs_checked_at = ? WHERE id = ?`,
		string(b), time.Now().UTC(), id)
	return err
}

// SetFileSubtitlesHI records which tracks are for the hearing-impaired.
func (s *Store) SetFileSubtitlesHI(ctx context.Context, id int64, hi map[string]bool) error {
	b, _ := json.Marshal(hi)
	_, err := s.db.ExecContext(ctx, `UPDATE files SET subtitles_hi = ? WHERE id = ?`, string(b), id)
	return err
}

// SubtitleOriginal is a subtitle as it was before it was cleaned or edited.
type SubtitleOriginal struct {
	Source string // where it came from, as in File.Subtitles
	Path   string // empty for a track inside the video
	Data   []byte
	Edited bool // changed in another way than by cleaning
}

// SaveSubtitleID remembers which text (as a hash) a subtitle of a provider has.
func (s *Store) SaveSubtitleID(ctx context.Context, provider, id, hash, release string) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO subtitle_ids (provider, sub_id, hash, release) VALUES (?,?,?,?)`, provider, id, hash, release)
	return err
}

// BlockedSubtitle is a blacklisted subtitle. It is blacklisted for every file;
// the rest is only there to recognise it.
type BlockedSubtitle struct {
	Hash     string `json:"hash"`
	Lang     string `json:"lang"`
	Name     string `json:"name"`     // of the deleted file
	Provider string `json:"provider"` // "" when that isn't known
	Release  string `json:"release"`
}

// BlockSubtitle blacklists a subtitle that was deleted from file f.
func (s *Store) BlockSubtitle(ctx context.Context, f File, b BlockedSubtitle) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO subtitle_blocklist (hash, media_id, season, episode, lang, name) VALUES (?,?,?,?,?,?)`,
		b.Hash, f.MediaID, f.Season, f.Episode, b.Lang, b.Name)
	return err
}

// BlockedSubtitles lists what was blacklisted for the movie or episode of f,
// also when that had another file then.
func (s *Store) BlockedSubtitles(ctx context.Context, f File) ([]BlockedSubtitle, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.hash, b.lang, b.name, COALESCE(MIN(i.provider), ''), COALESCE(i.release, '')
		FROM subtitle_blocklist b LEFT JOIN subtitle_ids i ON i.hash = b.hash
		WHERE b.media_id = ? AND b.season IS ? AND b.episode IS ? GROUP BY b.hash ORDER BY b.rowid`, f.MediaID, f.Season, f.Episode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BlockedSubtitle{}
	for rows.Next() {
		var b BlockedSubtitle
		if err := rows.Scan(&b.Hash, &b.Lang, &b.Name, &b.Provider, &b.Release); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) UnblockSubtitle(ctx context.Context, hash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM subtitle_blocklist WHERE hash = ?`, hash)
	return err
}

func (s *Store) SubtitleBlocked(ctx context.Context, hash string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM subtitle_blocklist WHERE hash = ?`, hash).Scan(&n)
	return n > 0, err
}

// SubtitleDownloaded reports whether seer once downloaded this text.
func (s *Store) SubtitleDownloaded(ctx context.Context, hash string) bool {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM subtitle_ids WHERE hash = ?`, hash).Scan(&n)
	return err == nil && n > 0
}

// SubtitleIDBlocked reports whether a subtitle of a provider is known to be a
// blacklisted one.
func (s *Store) SubtitleIDBlocked(ctx context.Context, provider, id string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM subtitle_ids i JOIN subtitle_blocklist b ON b.hash = i.hash
		WHERE i.provider = ? AND i.sub_id = ?`, provider, id).Scan(&n)
	return n > 0, err
}

// SaveSubtitleOriginal keeps the original of a cleaned subtitle. key (the lang
// column) is the language for "<video>.<lang>.srt", else the file name.
func (s *Store) SaveSubtitleOriginal(ctx context.Context, fileID int64, key string, o SubtitleOriginal) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO subtitle_originals (file_id, lang, source, path, data, edited)
		VALUES (?,?,?,?,?,?)`, fileID, key, o.Source, o.Path, o.Data, o.Edited)
	return err
}

// SubtitleOriginal returns ErrNotFound for a subtitle that was not cleaned or edited.
func (s *Store) SubtitleOriginal(ctx context.Context, fileID int64, key string) (SubtitleOriginal, error) {
	var o SubtitleOriginal
	err := s.db.QueryRowContext(ctx, `SELECT source, path, data, edited FROM subtitle_originals WHERE file_id = ? AND lang = ?`,
		fileID, key).Scan(&o.Source, &o.Path, &o.Data, &o.Edited)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrNotFound
	}
	return o, err
}

// SubtitleOriginalKeys lists what is kept for a file.
func (s *Store) SubtitleOriginalKeys(ctx context.Context, fileID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT lang FROM subtitle_originals WHERE file_id = ?`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSubtitleOriginal(ctx context.Context, fileID int64, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM subtitle_originals WHERE file_id = ? AND lang = ?`, fileID, key)
	return err
}

func (s *Store) queryFiles(ctx context.Context, q string, args ...any) ([]File, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []File{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) AddFile(ctx context.Context, f *File) error {
	f.AddedAt = time.Now().UTC()
	return s.db.QueryRowContext(ctx, `INSERT INTO files (media_id, season, episode, path, size, release, resolution,
		download_id, added_at) VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(path) DO UPDATE SET size = excluded.size, release = excluded.release,
			resolution = excluded.resolution, download_id = excluded.download_id, found = 0
		RETURNING id`, f.MediaID, f.Season, f.Episode, f.Path, f.Size, f.Release, f.Resolution, f.DownloadID,
		f.AddedAt).Scan(&f.ID)
}

// AddFoundFile records a file seer only knows from Jellyfin. One that it has
// already stays as it is.
func (s *Store) AddFoundFile(ctx context.Context, f File) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO files (media_id, season, episode, path, size, release, resolution, added_at, found)
		VALUES (?,?,?,?,?,?,?,?,1) ON CONFLICT(path) DO NOTHING`,
		f.MediaID, f.Season, f.Episode, f.Path, f.Size, f.Release, f.Resolution, time.Now().UTC())
	return err
}

// FileOwners tells which title every file belongs to, by its path.
func (s *Store) FileOwners(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, media_id FROM files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var path string
		var id int64
		if err := rows.Scan(&path, &id); err != nil {
			return nil, err
		}
		out[path] = id
	}
	return out, rows.Err()
}

func (s *Store) Files(ctx context.Context, mediaID int64) ([]File, error) {
	return s.queryFiles(ctx, `SELECT `+fileCols+` FROM files WHERE media_id = ? ORDER BY season, episode, path`, mediaID)
}

// DeleteFile forgets a file; the disk is not touched.
func (s *Store) DeleteFile(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, id)
	return err
}

// MovieFileDeleted records that a movie's file was deleted on purpose. It
// stops monitoring in the same step, so a search can't come in between.
func (s *Store) MovieFileDeleted(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET has_file = 0, monitored = 0, jellyfin_id = '' WHERE id = ?`, id)
	return err
}

// EpisodeFileDeleted does the same for one episode.
func (s *Store) EpisodeFileDeleted(ctx context.Context, mediaID int64, season, episode int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE episodes SET has_file = 0, monitored = 0 WHERE media_id = ? AND season = ? AND episode = ?`,
		mediaID, season, episode)
	return err
}

// Event is one line of history: something seer did or noticed.
type Event struct {
	ID      int64     `json:"id"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"` // requested, grabbed, imported, failed, removed, subtitle, ...
	MediaID int64     `json:"mediaId"`
	Title   string    `json:"title"`
	Detail  string    `json:"detail"`
	// PosterPath is that of the title now; only filled in by Events.
	PosterPath string `json:"posterPath,omitempty"`
}

func (s *Store) AddEvent(ctx context.Context, e *Event) error {
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	return s.db.QueryRowContext(ctx, `INSERT INTO events (at, kind, media_id, title, detail) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		e.At, e.Kind, e.MediaID, e.Title, e.Detail).Scan(&e.ID)
}

// Events lists history newest first. mediaID 0 means all media; kinds
// filters when given.
func (s *Store) Events(ctx context.Context, mediaID int64, limit, offset int, kinds ...string) ([]Event, error) {
	q := `SELECT e.id, e.at, e.kind, e.media_id, e.title, e.detail, COALESCE(m.poster_path, '')
		FROM events e LEFT JOIN media m ON m.id = e.media_id WHERE 1=1`
	var args []any
	if mediaID != 0 {
		q += ` AND e.media_id = ?`
		args = append(args, mediaID)
	}
	if len(kinds) > 0 {
		q += ` AND e.kind IN (?` + strings.Repeat(`, ?`, len(kinds)-1) + `)`
		for _, k := range kinds {
			args = append(args, k)
		}
	}
	if limit <= 0 {
		limit = 100
	}
	q += ` ORDER BY e.at DESC, e.id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.At, &e.Kind, &e.MediaID, &e.Title, &e.Detail, &e.PosterPath); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
