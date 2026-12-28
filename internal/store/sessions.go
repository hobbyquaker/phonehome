package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"
)

// SessionLifetime is how long a sign-in lasts.
const SessionLifetime = 12 * time.Hour

const timeFormat = "2006-01-02T15:04:05.000Z"

// Identity is a signed-in person.
type Identity struct {
	Subject  string `json:"-"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CreateSession opens a session and returns its token. Only the hash is stored.
func (s *Store) CreateSession(ctx context.Context, id Identity) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token, now := base64.RawURLEncoding.EncodeToString(b), time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now.Format(timeFormat)); err != nil {
		return "", err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, subject, username, name, created_at, expires_at) VALUES (?,?,?,?,?,?)`,
		hash(token), id.Subject, id.Username, id.Name, now.Format(timeFormat), now.Add(SessionLifetime).Format(timeFormat))
	return token, err
}

// Session returns who a token belongs to.
func (s *Store) Session(ctx context.Context, token string) (*Identity, error) {
	var id Identity
	err := s.db.QueryRowContext(ctx, `SELECT subject, username, name FROM sessions WHERE token_hash = ? AND expires_at > ?`,
		hash(token), time.Now().UTC().Format(timeFormat)).Scan(&id.Subject, &id.Username, &id.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &id, err
}

// DropSessions ends the sessions whose subject begins with prefix, except those of keep.
func (s *Store) DropSessions(ctx context.Context, prefix, keep string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE substr(subject, 1, length(?1)) = ?1 AND subject != ?2`, prefix, keep)
	return err
}

// DeleteSession ends a session.
func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hash(token))
	return err
}
