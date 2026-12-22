package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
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
}

// BlockedReleases lists what is blocked, newest first.
func (s *Store) BlockedReleases(ctx context.Context) ([]BlockedRelease, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.hash, b.name, b.title, b.reason, b.created_at,
			COALESCE(m.id, 0), COALESCE(m.title, ''), COALESCE(m.year, 0), COALESCE(m.poster_path, '')
		FROM (SELECT info_hash AS hash, '' AS name, media_id, title, reason, created_at FROM blocklist
			UNION ALL SELECT '', name, media_id, title, reason, created_at FROM blocked_names) b
		LEFT JOIN media m ON m.id = b.media_id ORDER BY b.created_at DESC, b.title`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BlockedRelease{}
	for rows.Next() {
		var b BlockedRelease
		if err := rows.Scan(&b.Hash, &b.Name, &b.Title, &b.Reason, &b.CreatedAt, &b.MediaID, &b.MediaTitle, &b.MediaYear, &b.PosterPath); err != nil {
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
	for _, table := range []string{"blocklist", "blocked_names"} {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+where, args...); err != nil {
			return err
		}
	}
	return nil
}

// ---- upgrades ----

// UpgradesDue lists monitored titles that seer didn't look for a better
// version of since the given time, the longest ago first.
func (s *Store) UpgradesDue(ctx context.Context, before time.Time) ([]Media, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mediaCols+` FROM media WHERE monitored = 1
		AND (upgrade_checked_at IS NULL OR upgrade_checked_at < ?)
		AND EXISTS (SELECT 1 FROM files f WHERE f.media_id = media.id)
		ORDER BY upgrade_checked_at IS NOT NULL, upgrade_checked_at, id`, before.UTC())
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

// ---- problems ----

// Problem is something that doesn't work at the moment.
type Problem struct {
	Key    string
	Name   string // what is broken, such as "qBittorrent"
	Detail string
	Since  time.Time
	Told   bool // people got a message about it
}

func (s *Store) Problems(ctx context.Context) (map[string]Problem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, name, detail, since, told FROM problems`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Problem{}
	for rows.Next() {
		var p Problem
		if err := rows.Scan(&p.Key, &p.Name, &p.Detail, &p.Since, &p.Told); err != nil {
			return nil, err
		}
		out[p.Key] = p
	}
	return out, rows.Err()
}

func (s *Store) SaveProblem(ctx context.Context, p Problem) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO problems (key, name, detail, since, told) VALUES (?,?,?,?,?)`,
		p.Key, p.Name, p.Detail, p.Since.UTC(), p.Told)
	return err
}

func (s *Store) DeleteProblem(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM problems WHERE key = ?`, key)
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
	_, err = db.ExecContext(ctx, `PRAGMA secure_delete = 1; DELETE FROM sessions; VACUUM;`)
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
		return fmt.Errorf("it was made by a newer version of seer, update seer first")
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
