package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// MediaInfo is what the library can be sorted and filtered by, next to what
// Media holds. It comes from TMDB and is filled in and refreshed in the
// background.
type MediaInfo struct {
	Genres []string `json:"genres"`
	Rating float64  `json:"rating"` // 0 when unknown
}

// MediaInfos returns what is known, per media id.
func (s *Store) MediaInfos(ctx context.Context) (map[int64]MediaInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT media_id, genres, rating FROM media_info`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]MediaInfo{}
	for rows.Next() {
		var id int64
		var genres string
		var i MediaInfo
		if err := rows.Scan(&id, &genres, &i.Rating); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(genres), &i.Genres)
		out[id] = i
	}
	return out, rows.Err()
}

// SaveMediaInfo stores what TMDB says about a title. With ok false the lookup
// failed: what was known stays, and the title is due again after a day.
func (s *Store) SaveMediaInfo(ctx context.Context, mediaID int64, i MediaInfo, ok bool, at time.Time) error {
	b, _ := json.Marshal(nonNil(i.Genres))
	_, err := s.db.ExecContext(ctx, `INSERT INTO media_info (media_id, genres, rating, found, checked_at) VALUES (?,?,?,?,?)
		ON CONFLICT(media_id) DO UPDATE SET checked_at = excluded.checked_at, found = excluded.found,
			genres = CASE WHEN excluded.found THEN excluded.genres ELSE genres END,
			rating = CASE WHEN excluded.found THEN excluded.rating ELSE rating END`,
		mediaID, string(b), i.Rating, ok, at.UTC())
	return err
}

// MediaDueInfo lists titles without info first, then those last looked up
// before old, or before retry when that lookup failed.
func (s *Store) MediaDueInfo(ctx context.Context, old, retry time.Time, limit int) ([]Media, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+mediaCols+` FROM media LEFT JOIN media_info i ON i.media_id = id
		WHERE i.media_id IS NULL OR i.checked_at < CASE WHEN i.found THEN ? ELSE ? END
		ORDER BY i.checked_at IS NOT NULL, i.checked_at, id LIMIT ?`, old.UTC(), retry.UTC(), limit)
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

// OnDisk is what the files of a title add up to.
type OnDisk struct {
	Size             int64
	MissingSubtitles bool // a file lacks one of the languages asked for
}

// OnDisk returns this per media id.
func (s *Store) OnDisk(ctx context.Context, languages []string) (map[int64]OnDisk, error) {
	missing, args := `0`, []any{}
	if len(languages) > 0 {
		missing = `MAX(EXISTS (SELECT 1 FROM json_each(subtitles) WHERE value = 'missing' AND key IN (?` + strings.Repeat(",?", len(languages)-1) + `)))`
		for _, l := range languages {
			args = append(args, l)
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT media_id, SUM(size), `+missing+` FROM files GROUP BY media_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]OnDisk{}
	for rows.Next() {
		var id int64
		var d OnDisk
		if err := rows.Scan(&id, &d.Size, &d.MissingSubtitles); err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, rows.Err()
}
