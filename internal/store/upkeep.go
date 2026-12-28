package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ---- blocked releases ----

// BlockedRelease is a release seer won't download by itself: a torrent by its
// info hash, or every release with a name.
type BlockedRelease struct {
	Hash       string    `json:"hash,omitempty"`
	Name       string    `json:"name,omitempty"` // normalised
	Title      string    `json:"title"`
	Reason     string    `json:"reason"`
	CreatedAt  time.Time `json:"createdAt"`
	MediaID    int64     `json:"mediaId"` // 0 when that is no longer in the library
	MediaTitle string    `json:"mediaTitle"`
	MediaYear  int       `json:"mediaYear"`
	PosterPath string    `json:"posterPath"`
	// Only means other titles can still get it.
	Only bool `json:"only"`
}

// BlockedReleases lists what is blocked, newest first.
func (s *Store) BlockedReleases(ctx context.Context) ([]BlockedRelease, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.hash, b.name, b.title, b.reason, b.created_at,
			COALESCE(m.id, 0), COALESCE(m.title, ''), COALESCE(m.year, 0), COALESCE(m.poster_path, ''), b.only_this
		FROM (SELECT info_hash AS hash, '' AS name, media_id, title, reason, created_at, 0 AS only_this FROM blocklist
			UNION ALL SELECT '', name, media_id, title, reason, created_at, 0 FROM blocked_names
			UNION ALL SELECT info_hash, '', media_id, title, reason, created_at, 1 FROM wrong_releases) b
		LEFT JOIN media m ON m.id = b.media_id ORDER BY b.created_at DESC, b.title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BlockedRelease{}
	for rows.Next() {
		var b BlockedRelease
		if err := rows.Scan(&b.Hash, &b.Name, &b.Title, &b.Reason, &b.CreatedAt, &b.MediaID, &b.MediaTitle, &b.MediaYear, &b.PosterPath, &b.Only); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Unblock takes one release off the list, by its hash or its name.
func (s *Store) Unblock(ctx context.Context, hash, name string) error {
	q, arg := `DELETE FROM blocklist WHERE info_hash = ?`, hash
	if hash == "" {
		q, arg = `DELETE FROM blocked_names WHERE name = ?`, name
	}
	res, err := s.db.ExecContext(ctx, q, arg)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UnblockMedia takes everything of one title off the list. With 0 that is
// what belongs to titles that are no longer in the library.
func (s *Store) UnblockMedia(ctx context.Context, mediaID int64) error {
	where, args := `media_id = ?`, []any{mediaID}
	if mediaID == 0 {
		where, args = `media_id IS NULL OR media_id NOT IN (SELECT id FROM media)`, nil
	}
	for _, table := range []string{"blocklist", "blocked_names", "wrong_releases"} {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+where, args...); err != nil {
			return err
		}
	}
	return nil
}

// ---- upgrades ----

// UpgradableFiles are the ids of the files of a title that a better version may
// replace, by the download they came from.
func (s *Store) UpgradableFiles(ctx context.Context, mediaID int64) (map[int64]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.id FROM files f JOIN downloads d ON d.id = f.download_id
		WHERE f.media_id = ? AND d.upgradable = 1`, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// UpgradesDue lists monitored titles with files that may be upgraded, by their
// own setting or else by the one in Settings (inSettings), that seer didn't
// look for a better version of since the given time, the longest ago first.
func (s *Store) UpgradesDue(ctx context.Context, before time.Time, inSettings bool) ([]Media, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mediaCols+` FROM media WHERE monitored = 1
		AND (upgrade_checked_at IS NULL OR upgrade_checked_at < ?)
		AND (upgrades = 'on' AND EXISTS (SELECT 1 FROM files f WHERE f.media_id = media.id)
			OR upgrades = '' AND ? AND EXISTS (SELECT 1 FROM files f JOIN downloads d ON d.id = f.download_id WHERE f.media_id = media.id AND d.upgradable = 1))
		ORDER BY upgrade_checked_at IS NOT NULL, upgrade_checked_at, id`, before.UTC(), inSettings)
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

func (s *Store) TouchUpgrade(ctx context.Context, id int64, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET upgrade_checked_at = ? WHERE id = ?`, at.UTC(), id)
	return err
}

// ---- subtitles seer picked ----

// SubtitleScore is how well a subtitle matched that seer picked by itself.
type SubtitleScore struct {
	FileID  int64
	Lang    string
	Score   float64
	Hash    string // of the text as it was written
	AddedAt time.Time
}

func (s *Store) SaveSubtitleScore(ctx context.Context, sc SubtitleScore) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO subtitle_scores (file_id, lang, score, hash, added_at, checked_at)
		VALUES (?,?,?,?,?,?)`, sc.FileID, sc.Lang, sc.Score, sc.Hash, sc.AddedAt.UTC(), sc.AddedAt.UTC())
	return err
}

func (s *Store) DeleteSubtitleScore(ctx context.Context, fileID int64, lang string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM subtitle_scores WHERE file_id = ? AND lang = ?`, fileID, lang)
	return err
}

func (s *Store) TouchSubtitleScore(ctx context.Context, fileID int64, lang string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE subtitle_scores SET checked_at = ? WHERE file_id = ? AND lang = ?`, at.UTC(), fileID, lang)
	return err
}

// SubtitleScoresDue lists subtitles that were added after the first time and
// not compared with others since the second.
func (s *Store) SubtitleScoresDue(ctx context.Context, addedAfter, checkedBefore time.Time) ([]SubtitleScore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT file_id, lang, score, hash, added_at FROM subtitle_scores
		WHERE added_at > ? AND checked_at < ? ORDER BY checked_at LIMIT 50`, addedAfter.UTC(), checkedBefore.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SubtitleScore
	for rows.Next() {
		var sc SubtitleScore
		if err := rows.Scan(&sc.FileID, &sc.Lang, &sc.Score, &sc.Hash, &sc.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// RenameFile records that a file and what is named after it moved: from and to
// of each, the video first.
func (s *Store) RenameFile(ctx context.Context, id int64, moves [][2]string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE files SET path = ? WHERE id = ?`, moves[0][1], id); err != nil {
		return err
	}
	if err := renameOriginals(ctx, tx, id, moves[1:]); err != nil {
		return err
	}
	return tx.Commit()
}

// MoveFile gives a file to another movie or episode. moves are the video and
// then its subtitles, from and to; subs are those that came along.
func (s *Store) MoveFile(ctx context.Context, f File, mediaID int64, season, episode *int, moves [][2]string, subs map[string]string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b, _ := json.Marshal(subs)
	if _, err := tx.ExecContext(ctx, `UPDATE files SET media_id = ?, season = ?, episode = ?, path = ?, subtitles = ?, subs_checked_at = NULL
		WHERE id = ?`, mediaID, season, episode, moves[0][1], string(b), f.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM subtitle_scores WHERE file_id = ?`, f.ID); err != nil {
		return err
	}
	if err := renameOriginals(ctx, tx, f.ID, moves[1:]); err != nil {
		return err
	}
	return tx.Commit()
}

func renameOriginals(ctx context.Context, tx *sql.Tx, id int64, moves [][2]string) error {
	for _, m := range moves {
		// An original is kept under a language, or under the file's name.
		if _, err := tx.ExecContext(ctx, `UPDATE subtitle_originals SET lang = CASE lang WHEN ? THEN ? ELSE lang END,
			path = CASE path WHEN ? THEN ? ELSE path END WHERE file_id = ?`,
			filepath.Base(m[0]), filepath.Base(m[1]), m[0], m[1], id); err != nil {
			return err
		}
	}
	return nil
}

// ---- outages ----

// Outage is something that doesn't work at the moment.
type Outage struct {
	Key    string
	Name   string // what is broken, such as "qBittorrent"
	Detail string
	Since  time.Time
	Told   bool // people got a message about it
}

func (s *Store) Outages(ctx context.Context) (map[string]Outage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, name, detail, since, told FROM outages`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Outage{}
	for rows.Next() {
		var p Outage
		if err := rows.Scan(&p.Key, &p.Name, &p.Detail, &p.Since, &p.Told); err != nil {
			return nil, err
		}
		out[p.Key] = p
	}
	return out, rows.Err()
}

func (s *Store) SaveOutage(ctx context.Context, p Outage) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO outages (key, name, detail, since, told) VALUES (?,?,?,?,?)`,
		p.Key, p.Name, p.Detail, p.Since.UTC(), p.Told)
	return err
}

func (s *Store) DeleteOutage(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM outages WHERE key = ?`, key)
	return err
}

// ---- backup ----

// Snapshot writes a copy of the database to path, which must not exist yet.
// Sign-ins are left out: whoever has the file could use them.
func (s *Store) Snapshot(ctx context.Context, path string) error {
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, `PRAGMA secure_delete = 1; DELETE FROM sessions; DELETE FROM mcp_tokens; DELETE FROM mcp_connections; VACUUM;`)
	return err
}

// Check reports whether the file at path is a database of seer that this
// version can use. It brings the file up to date with this version.
func Check(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var ok string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&ok); err != nil || ok != "ok" {
		return fmt.Errorf("the database in it is damaged or is no database")
	}
	var version, tables int
	err = db.QueryRowContext(ctx, `SELECT version, (SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'
		AND name IN ('settings','media','episodes','requests','downloads','files','users')) FROM schema_version`).Scan(&version, &tables)
	if err != nil || version < 1 {
		return fmt.Errorf("the database in it is not one of seer")
	}
	if version > len(migrations) {
		return fmt.Errorf("it was made by a newer version of seer. Update seer first")
	}
	if tables < 7 && version == len(migrations) {
		return fmt.Errorf("the database in it is not complete")
	}
	db.Close()
	st, err := Open(path)
	if err != nil {
		return fmt.Errorf("the database in it can't be brought up to date: %w", err)
	}
	return st.Close()
}
