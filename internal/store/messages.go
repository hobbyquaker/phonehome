package store

import (
	"context"
	"time"
)

// The states of a message.
const (
	MessageWaiting = "waiting"
	MessageSent    = "sent"
	MessageFailed  = "failed"
)

// Message is a row of messages.
type Message struct {
	ID      int64  `json:"id"`
	Channel string `json:"channel"`
	Reason  string `json:"reason"`

	Title     string    `json:"title"`
	Body      string    `json:"body"`
	State     string    `json:"state"`
	Tries     int       `json:"tries"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
	NextAt    time.Time `json:"next_at"`
}

// AddMessage puts a message in the queue and forgets those older than ninety days.
func (s *Store) AddMessage(ctx context.Context, m *Message) error {
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM messages WHERE created_at < ?`, now.AddDate(0, 0, -90).Format(timeFormat)); err != nil {
		return err
	}
	m.State, m.CreatedAt, m.NextAt = MessageWaiting, now, now
	res, err := s.db.ExecContext(ctx, `INSERT INTO messages (channel, reason, title, body, state, created_at, next_at) VALUES (?,?,?,?,?,?,?)`,
		m.Channel, m.Reason, m.Title, m.Body, m.State, now.Format(timeFormat), now.Format(timeFormat))
	if err != nil {
		return err
	}
	m.ID, err = res.LastInsertId()
	return err
}

// UpdateMessage records a try.
func (s *Store) UpdateMessage(ctx context.Context, m *Message) error {
	_, err := s.db.ExecContext(ctx, `UPDATE messages SET state = ?, tries = ?, error = ?, next_at = ? WHERE id = ?`,
		m.State, m.Tries, m.Error, m.NextAt.UTC().Format(timeFormat), m.ID)
	return err
}

// Messages returns the newest messages, or with waiting only those in the queue, oldest first.
func (s *Store) Messages(ctx context.Context, waiting bool, limit int) ([]*Message, error) {
	q := `SELECT id, channel, reason, title, body, state, tries, error, created_at, next_at FROM messages `
	if waiting {
		q += `WHERE state = 'waiting' ORDER BY id LIMIT ?`
	} else {
		q += `ORDER BY id DESC LIMIT ?`
	}
	rows, err := s.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Message{}
	for rows.Next() {
		var m Message
		var created, next string
		if err := rows.Scan(&m.ID, &m.Channel, &m.Reason, &m.Title, &m.Body, &m.State, &m.Tries, &m.Error, &created, &next); err != nil {
			return nil, err
		}
		m.CreatedAt, _ = time.Parse(timeFormat, created)
		m.NextAt, _ = time.Parse(timeFormat, next)
		out = append(out, &m)
	}
	return out, rows.Err()
}
