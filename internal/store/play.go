package store

import (
	"context"
	"encoding/json"
)

// KeepPlayState remembers v under key, and forgets the key when v is nil.
func (s *Store) KeepPlayState(ctx context.Context, key string, v any) error {
	if v == nil {
		_, err := s.db.ExecContext(ctx, `DELETE FROM play_state WHERE key = ?`, key)
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO play_state (key, data) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET data = excluded.data`, key, string(b))
	return err
}

// PlayState reads into v what was kept under key. Without anything it leaves v
// as it is.
func (s *Store) PlayState(ctx context.Context, key string, v any) error {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(data), '') FROM play_state WHERE key = ?`, key).Scan(&data)
	if err != nil || data == "" {
		return err
	}
	return json.Unmarshal([]byte(data), v)
}
