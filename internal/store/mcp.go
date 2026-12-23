package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// Kinds of tokens Claude has.
const (
	MCPAccess  = "access"
	MCPRefresh = "refresh"
)

// refreshGrace is how long a refresh token still works after it was used, for
// when the answer with the new one got lost.
const refreshGrace = time.Minute

// MCPConnection is an app that someone let into the MCP server.
type MCPConnection struct {
	ID         int64     `json:"id"`
	UserID     string    `json:"-"`
	UserName   string    `json:"user"`
	Client     string    `json:"client"` // what the app calls itself
	ClientHash string    `json:"-"`
	CreatedAt  time.Time `json:"createdAt"`
	UsedAt     time.Time `json:"usedAt"`
}

// MCPToken is a new token, with how long it lasts.
type MCPToken struct {
	Kind, Token string
	Expires     time.Time
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// MCPKey is what the MCP server seals its forms and client ids with. It is
// made on first use.
func (s *Store) MCPKey(ctx context.Context) ([]byte, error) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO mcp_key (id, key) VALUES (1, ?) ON CONFLICT(id) DO NOTHING`, key); err != nil {
		return nil, err
	}
	err := s.db.QueryRowContext(ctx, `SELECT key FROM mcp_key WHERE id = 1`).Scan(&key)
	return key, err
}

// AddMCPConnection records a sign-in with its first tokens.
func (s *Store) AddMCPConnection(ctx context.Context, c MCPConnection, tokens ...MCPToken) error {
	return s.mcpTx(ctx, func(tx *sql.Tx) error {
		now := time.Now().UTC()
		// Connections whose last token has expired can't come back.
		if _, err := tx.ExecContext(ctx, `DELETE FROM mcp_tokens WHERE expires < ?`, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM mcp_connections WHERE id NOT IN (SELECT connection_id FROM mcp_tokens)`); err != nil {
			return err
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO mcp_connections (user_id, client, client_hash, created_at, used_at) VALUES (?,?,?,?,?) RETURNING id`,
			c.UserID, c.Client, c.ClientHash, now, now).Scan(&id)
		if err != nil {
			return err
		}
		return addMCPTokens(ctx, tx, id, tokens)
	})
}

// RefreshMCP trades a refresh token for new tokens. It is ErrNotFound when the
// token doesn't work (any more), or belongs to another app.
func (s *Store) RefreshMCP(ctx context.Context, refresh, clientHash string, tokens ...MCPToken) error {
	return s.mcpTx(ctx, func(tx *sql.Tx) error {
		now := time.Now().UTC()
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT c.id FROM mcp_tokens t JOIN mcp_connections c ON c.id = t.connection_id
			WHERE t.hash = ? AND t.kind = ? AND t.expires > ? AND c.client_hash = ?`, hashToken(refresh), MCPRefresh, now, clientHash).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM mcp_tokens WHERE connection_id = ? AND expires < ?`, id, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE mcp_tokens SET expires = MIN(expires, ?) WHERE hash = ?`, now.Add(refreshGrace), hashToken(refresh)); err != nil {
			return err
		}
		return addMCPTokens(ctx, tx, id, tokens)
	})
}

// MCPUser is who an access token was given to, and until when it works.
func (s *Store) MCPUser(ctx context.Context, access string) (User, time.Time, error) {
	var id int64
	var userID string
	var expires, used time.Time
	now := time.Now().UTC()
	err := s.db.QueryRowContext(ctx, `SELECT c.id, c.user_id, c.used_at, t.expires FROM mcp_tokens t
		JOIN mcp_connections c ON c.id = t.connection_id JOIN users u ON u.id = c.user_id
		WHERE t.hash = ? AND t.kind = ? AND t.expires > ? AND u.disabled = 0 AND u.gone = 0`, hashToken(access), MCPAccess, now).Scan(&id, &userID, &used, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, expires, ErrNotFound
	}
	if err != nil {
		return User{}, expires, err
	}
	if now.Sub(used) > time.Minute {
		if _, err := s.db.ExecContext(ctx, `UPDATE mcp_connections SET used_at = ? WHERE id = ?`, now, id); err != nil {
			return User{}, expires, err
		}
	}
	u, err := s.User(ctx, userID)
	return u, expires, err
}

// MCPConnections lists the apps that can still get in, last used first.
func (s *Store) MCPConnections(ctx context.Context) ([]MCPConnection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.user_id, u.name, c.client, c.client_hash, c.created_at, c.used_at
		FROM mcp_connections c JOIN users u ON u.id = c.user_id
		WHERE EXISTS (SELECT 1 FROM mcp_tokens t WHERE t.connection_id = c.id AND t.expires > ?) ORDER BY c.used_at DESC, c.id DESC`, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPConnection{}
	for rows.Next() {
		var c MCPConnection
		if err := rows.Scan(&c.ID, &c.UserID, &c.UserName, &c.Client, &c.ClientHash, &c.CreatedAt, &c.UsedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteMCPConnection ends one, with its tokens.
func (s *Store) DeleteMCPConnection(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM mcp_connections WHERE id = ?`, id)
	return err
}

func addMCPTokens(ctx context.Context, tx *sql.Tx, id int64, tokens []MCPToken) error {
	for _, t := range tokens {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mcp_tokens (hash, connection_id, kind, expires) VALUES (?,?,?,?)`,
			hashToken(t.Token), id, t.Kind, t.Expires.UTC()); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) mcpTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
