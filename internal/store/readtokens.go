package store

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

const (
	// ReadTokenPrefix begins every token of ReadTokens, so that one that got lost somewhere is recognised.
	ReadTokenPrefix = "ph_"
	// MaxReadTokens is how many there may be.
	MaxReadTokens = 20
	// UsedEvery is how exactly the last use is known: a dashboard that asks all the time shall not write all the time.
	UsedEvery = 10 * time.Minute

	readTokenLength = len(ReadTokenPrefix) + 43 // 32 bytes in base64
)

// The two reasons why a token cannot be made.
var (
	ErrNameTaken = errors.New("there is a token with this name")
	ErrTooMany   = errors.New("too many tokens")
)

// ReadToken is a key for dashboards. The key itself is known only to whoever has it.
type ReadToken struct {
	ID      int64
	Name    string
	Devices bool // single devices too, not only sums of the house
	Created time.Time
	Used    time.Time // zero: never

	hash string
}

// ReadTokens lists the keys, the oldest first.
func (s *Store) ReadTokens(ctx context.Context) ([]ReadToken, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, token_hash, devices, created_at, used_at FROM read_tokens ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReadToken{}
	for rows.Next() {
		var x ReadToken
		var created, used string
		if err := rows.Scan(&x.ID, &x.Name, &x.hash, &x.Devices, &created, &used); err != nil {
			return nil, err
		}
		x.Created, _ = time.Parse(timeFormat, created)
		x.Used, _ = time.Parse(timeFormat, used)
		out = append(out, x)
	}
	return out, rows.Err()
}

// AddReadToken makes a key and returns it, for the only time.
func (s *Store) AddReadToken(ctx context.Context, name string, devices bool, now time.Time) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := ReadTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	var all, same int
	if err := tx.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN name = ? THEN 1 END) FROM read_tokens`, name).Scan(&all, &same); err != nil {
		return "", err
	}
	if same > 0 {
		return "", ErrNameTaken
	}
	if all >= MaxReadTokens {
		return "", ErrTooMany
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO read_tokens (name, token_hash, devices, created_at) VALUES (?,?,?,?)`, name, hash(token), devices, now.UTC().Format(timeFormat)); err != nil {
		return "", err
	}
	return token, tx.Commit()
}

// DeleteReadToken ends a key at once and returns its name.
func (s *Store) DeleteReadToken(ctx context.Context, id int64) (name string, err error) {
	err = s.db.QueryRowContext(ctx, `DELETE FROM read_tokens WHERE id = ? RETURNING name`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return name, err
}

// FindReadToken returns the one of list that a key belongs to, or nil.
func FindReadToken(list []ReadToken, token string) *ReadToken {
	if len(token) != readTokenLength || !strings.HasPrefix(token, ReadTokenPrefix) {
		return nil
	}
	var found *ReadToken
	h := []byte(hash(token))
	for i := range list { // all of them, whichever fits
		if subtle.ConstantTimeCompare(h, []byte(list[i].hash)) == 1 {
			found = &list[i]
		}
	}
	return found
}

// ReadTokenUsed notes a use, unless one was noted a short time ago.
func (s *Store) ReadTokenUsed(ctx context.Context, x *ReadToken, now time.Time) error {
	if d := now.Sub(x.Used); d >= 0 && d < UsedEvery {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE read_tokens SET used_at = ? WHERE id = ?`, now.UTC().Format(timeFormat), x.ID)
	return err
}
