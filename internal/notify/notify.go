// Package notify sends short messages. It works from a queue in the database: whatever goes wrong here never holds up the
// counting, it is only shown.
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/hobbyquaker/phonehome/internal/store"
)

// Message is what is said. Short is for channels outside the house: no names of devices, no destinations, no addresses.
type Message struct {
	Reason      string
	Title       string
	Text, Short string
}

// Channel is a way to send.
type Channel interface {
	Name() string
	// Outside: the message leaves the house, so it gets the short text.
	Outside() bool
	// To describes the receiver without a secret.
	To() string
	Send(ctx context.Context, title, text string) error
}

// Service is the queue.
type Service struct {
	store    *store.Store
	log      *slog.Logger
	Channels []Channel
	changed  func()
	wake     chan struct{}
	// Waits are the pauses after a failed try; after the last one it is given up.
	Waits []time.Duration
}

// New returns the queue; changed is called when the state of a message changes.
func New(st *store.Store, log *slog.Logger, changed func(), channels ...Channel) *Service {
	return &Service{store: st, log: log, Channels: channels, changed: changed, wake: make(chan struct{}, 1),
		Waits: []time.Duration{20 * time.Second, 2 * time.Minute, 15 * time.Minute}}
}

// Add queues a message for every channel. It does not wait and returns no error: there is nobody who could use it.
func (s *Service) Add(m Message) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, c := range s.Channels {
		text := m.Text
		if c.Outside() {
			text = m.Short
		}
		if err := s.store.AddMessage(ctx, &store.Message{Channel: c.Name(), Reason: m.Reason, Title: m.Title, Body: text}); err != nil {
			s.log.Error("cannot queue a message", "err", err)
		}
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run sends until ctx ends. What waits then is sent after the next start.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		s.Flush(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

// Flush tries every message that is due once.
func (s *Service) Flush(ctx context.Context) {
	list, err := s.store.Messages(ctx, true, 50)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("messages", "err", err)
		}
		return
	}
	for _, m := range list {
		if time.Now().Before(m.NextAt) || ctx.Err() != nil {
			continue
		}
		i := slices.IndexFunc(s.Channels, func(c Channel) bool { return c.Name() == m.Channel })
		if i < 0 {
			err = fmt.Errorf("dieser Weg ist nicht mehr eingerichtet")
		} else {
			err = s.send(ctx, s.Channels[i], m.Title, m.Body)
		}
		if err != nil && ctx.Err() != nil {
			return // the end of the program is no failure of the message
		}
		m.Tries++
		switch {
		case err == nil:
			m.State, m.Error = store.MessageSent, ""
		case i < 0 || m.Tries > len(s.Waits):
			m.State, m.Error = store.MessageFailed, err.Error()
		default:
			m.Error, m.NextAt = err.Error(), time.Now().Add(s.Waits[m.Tries-1])
		}
		if err != nil {
			s.log.Warn("message not sent", "channel", m.Channel, "try", m.Tries, "err", err)
		}
		if err := s.store.UpdateMessage(ctx, m); err != nil {
			s.log.Error("messages", "err", err)
			return // otherwise it would be sent again and again
		}
		s.changed()
	}
}

func (s *Service) send(ctx context.Context, c Channel, title, text string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return c.Send(ctx, title, text)
}

// Test sends at once and returns the error.
func (s *Service) Test(ctx context.Context, channel string) error {
	for _, c := range s.Channels {
		if c.Name() == channel {
			return s.send(ctx, c, "phonehome: Test", "Das ist eine Testnachricht. Der Weg funktioniert.")
		}
	}
	return store.ErrNotFound
}
