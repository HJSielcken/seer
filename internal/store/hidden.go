package store

import (
	"context"
	"time"
)

// HiddenTitle is a movie or series somebody doesn't want to see. MediaID is 0
// when it isn't in the library.
type HiddenTitle struct {
	Type       string    `json:"type"`
	TMDBID     int64     `json:"tmdbId"`
	Title      string    `json:"title"`
	Year       int       `json:"year"`
	PosterPath string    `json:"posterPath"`
	HiddenAt   time.Time `json:"hiddenAt"`
	MediaID    int64     `json:"mediaId,omitempty"`
}

// HideTitle hides a title for one user. Hiding it again changes nothing.
func (s *Store) HideTitle(ctx context.Context, userID string, h HiddenTitle) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO hidden_titles (user_id, type, tmdb_id, title, year, poster_path, hidden_at)
		VALUES (?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, userID, h.Type, h.TMDBID, h.Title, h.Year, h.PosterPath, time.Now().UTC())
	return err
}

// ShowTitle takes a title off what a user hid.
func (s *Store) ShowTitle(ctx context.Context, userID, typ string, tmdbID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM hidden_titles WHERE user_id = ? AND type = ? AND tmdb_id = ?`, userID, typ, tmdbID)
	return err
}

// HiddenTitles lists what a user hid, the latest first.
func (s *Store) HiddenTitles(ctx context.Context, userID string) ([]HiddenTitle, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT h.type, h.tmdb_id, h.title, h.year, h.poster_path, h.hidden_at, COALESCE(m.id, 0)
		FROM hidden_titles h LEFT JOIN media m ON m.type = h.type AND m.tmdb_id = h.tmdb_id
		WHERE h.user_id = ? ORDER BY h.hidden_at DESC, h.title`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HiddenTitle{}
	for rows.Next() {
		var h HiddenTitle
		if err := rows.Scan(&h.Type, &h.TMDBID, &h.Title, &h.Year, &h.PosterPath, &h.HiddenAt, &h.MediaID); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
