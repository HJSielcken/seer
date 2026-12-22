package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// ---- problems ----

const (
	ProblemOpen   = "open"
	ProblemSolved = "solved"
)

// Problem is something wrong with a title, reported by someone who watched it.
type Problem struct {
	ID         int64      `json:"id"`
	MediaID    int64      `json:"mediaId"`
	Season     *int       `json:"season"` // of a series; without one it is about all of it
	Episode    *int       `json:"episode"`
	Kind       string     `json:"kind"`
	Text       string     `json:"text"`
	UserID     string     `json:"userId"`
	UserName   string     `json:"userName"`
	Tell       bool       `json:"tell"` // they asked to hear about the answer
	Status     string     `json:"status"`
	Answer     string     `json:"answer"`
	AnsweredBy string     `json:"answeredBy"`
	AnsweredAt *time.Time `json:"answeredAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

const problemCols = `id, media_id, season, episode, kind, text, user_id, user_name, tell, status, answer, answered_by, answered_at, created_at`

func scanProblem(sc scanner) (Problem, error) {
	var p Problem
	var at sql.NullTime
	err := sc.Scan(&p.ID, &p.MediaID, &p.Season, &p.Episode, &p.Kind, &p.Text, &p.UserID, &p.UserName, &p.Tell, &p.Status,
		&p.Answer, &p.AnsweredBy, &at, &p.CreatedAt)
	if at.Valid {
		p.AnsweredAt = &at.Time
	}
	return p, err
}

func (s *Store) AddProblem(ctx context.Context, p *Problem) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	p.Status = ProblemOpen
	return s.db.QueryRowContext(ctx, `INSERT INTO problems (media_id, season, episode, kind, text, user_id, user_name, tell, status, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?) RETURNING id`,
		p.MediaID, p.Season, p.Episode, p.Kind, p.Text, p.UserID, p.UserName, p.Tell, p.Status, p.CreatedAt).Scan(&p.ID)
}

func (s *Store) Problem(ctx context.Context, id int64) (Problem, error) {
	p, err := scanProblem(s.db.QueryRowContext(ctx, `SELECT `+problemCols+` FROM problems WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// Problems lists open ones first, then newest first. userID, status and
// mediaID filter when set.
func (s *Store) Problems(ctx context.Context, userID, status string, mediaID int64) ([]Problem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+problemCols+` FROM problems
		WHERE (? = '' OR user_id = ?) AND (? = '' OR status = ?) AND (? = 0 OR media_id = ?)
		ORDER BY status = 'solved', created_at DESC, id DESC LIMIT 500`, userID, userID, status, status, mediaID, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Problem{}
	for rows.Next() {
		p, err := scanProblem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AnswerProblem stores the answer and whether the problem is solved.
func (s *Store) AnswerProblem(ctx context.Context, p Problem) error {
	_, err := s.db.ExecContext(ctx, `UPDATE problems SET status = ?, answer = ?, answered_by = ?, answered_at = ? WHERE id = ?`,
		p.Status, p.Answer, p.AnsweredBy, p.AnsweredAt, p.ID)
	return err
}

func (s *Store) DeleteProblem(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM problems WHERE id = ?`, id)
	return err
}

// ---- push ----

// PushSubscription is a browser that gets a user's notifications.
type PushSubscription struct {
	Endpoint  string    `json:"endpoint"`
	UserID    string    `json:"-"`
	P256dh    string    `json:"-"`
	Auth      string    `json:"-"`
	Device    string    `json:"device"`
	CreatedAt time.Time `json:"createdAt"`
}

const maxDevices = 20 // per user; the oldest make room

// SavePush remembers a browser. When somebody else signs in there, it becomes
// theirs.
func (s *Store) SavePush(ctx context.Context, p PushSubscription) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth, device, created_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT(endpoint) DO UPDATE SET user_id = excluded.user_id, p256dh = excluded.p256dh, auth = excluded.auth, device = excluded.device`,
		p.Endpoint, p.UserID, p.P256dh, p.Auth, p.Device, time.Now().UTC()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id = ? AND endpoint != ? AND endpoint NOT IN
		(SELECT endpoint FROM push_subscriptions WHERE user_id = ? AND endpoint != ? ORDER BY created_at DESC, rowid DESC LIMIT ?)`,
		p.UserID, p.Endpoint, p.UserID, p.Endpoint, maxDevices-1); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) PushSubscriptions(ctx context.Context, userID string) ([]PushSubscription, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT endpoint, user_id, p256dh, auth, device, created_at FROM push_subscriptions
		WHERE user_id = ? ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PushSubscription{}
	for rows.Next() {
		var p PushSubscription
		if err := rows.Scan(&p.Endpoint, &p.UserID, &p.P256dh, &p.Auth, &p.Device, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePush forgets a browser. With a userID, only when it is theirs.
func (s *Store) DeletePush(ctx context.Context, endpoint, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE endpoint = ? AND (? = '' OR user_id = ?)`, endpoint, userID, userID)
	return err
}

// ---- collections ----

// Collection is a series of films that is followed: new ones are requested.
type Collection struct {
	TMDBID    int64     `json:"tmdbId"`
	Name      string    `json:"name"`
	Known     []int64   `json:"-"` // films that were dealt with
	UserID    string    `json:"-"`
	UserName  string    `json:"followedBy"`
	CreatedAt time.Time `json:"createdAt"`
}

const collectionCols = `tmdb_id, name, known, user_id, user_name, created_at`

func scanCollection(sc scanner) (Collection, error) {
	var c Collection
	var known string
	err := sc.Scan(&c.TMDBID, &c.Name, &known, &c.UserID, &c.UserName, &c.CreatedAt)
	_ = json.Unmarshal([]byte(known), &c.Known)
	return c, err
}

// SaveCollection follows a collection, or stores what is known of it now.
func (s *Store) SaveCollection(ctx context.Context, c Collection) error {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.Known == nil {
		c.Known = []int64{}
	}
	b, _ := json.Marshal(c.Known)
	_, err := s.db.ExecContext(ctx, `INSERT INTO followed_collections (tmdb_id, name, known, user_id, user_name, created_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT(tmdb_id) DO UPDATE SET name = excluded.name, known = excluded.known`,
		c.TMDBID, c.Name, string(b), c.UserID, c.UserName, c.CreatedAt)
	return err
}

// Collection returns a followed collection.
func (s *Store) Collection(ctx context.Context, tmdbID int64) (Collection, error) {
	c, err := scanCollection(s.db.QueryRowContext(ctx, `SELECT `+collectionCols+` FROM followed_collections WHERE tmdb_id = ?`, tmdbID))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (s *Store) Collections(ctx context.Context) ([]Collection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+collectionCols+` FROM followed_collections ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Collection{}
	for rows.Next() {
		c, err := scanCollection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) DeleteCollection(ctx context.Context, tmdbID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM followed_collections WHERE tmdb_id = ?`, tmdbID)
	return err
}

// ---- clean-up ----

// KeepTitle leaves a title out of the clean-up suggestions, or puts it back.
func (s *Store) KeepTitle(ctx context.Context, mediaID int64, by string, keep bool) error {
	if !keep {
		_, err := s.db.ExecContext(ctx, `DELETE FROM kept_titles WHERE media_id = ?`, mediaID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO kept_titles (media_id, kept_by, kept_at) VALUES (?,?,?) ON CONFLICT(media_id) DO NOTHING`,
		mediaID, by, time.Now().UTC())
	return err
}

// KeptTitles tells who kept each title that is left out.
func (s *Store) KeptTitles(ctx context.Context) (map[int64]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT media_id, kept_by FROM kept_titles`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var by string
		if err := rows.Scan(&id, &by); err != nil {
			return nil, err
		}
		out[id] = by
	}
	return out, rows.Err()
}

// DiskUse sums the files seer knows, per title.
type DiskUse struct {
	Files int
	Size  int64
}

func (s *Store) DiskUse(ctx context.Context) (map[int64]DiskUse, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT media_id, COUNT(*), SUM(size) FROM files GROUP BY media_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]DiskUse{}
	for rows.Next() {
		var id int64
		var d DiskUse
		if err := rows.Scan(&id, &d.Files, &d.Size); err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, rows.Err()
}
