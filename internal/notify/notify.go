// Package notify sends short messages. It works from a queue in the database: whatever goes wrong here never holds up the
// counting, it is only shown.
package notify

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"
	"time"

	"github.com/hobbyquaker/phonehome/internal/lang"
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
	lang     atomic.Value // lang.Code
	wake     chan struct{}
	// Waits are the pauses after a failed try; after the last one it is given up.
	Waits []time.Duration
}

// New returns the queue; changed is called when the state of a message changes.
func New(st *store.Store, log *slog.Logger, changed func(), channels ...Channel) *Service {
	return &Service{store: st, log: log, Channels: channels, changed: changed, wake: make(chan struct{}, 1),
		Waits: []time.Duration{20 * time.Second, 2 * time.Minute, 15 * time.Minute}}
}

const keyLang = "language"

// Lang is the language of messages, and of what dashboards read. English until somebody chooses.
func (s *Service) Lang() lang.Code {
	if c, ok := s.lang.Load().(lang.Code); ok {
		return c
	}
	return lang.EN
}

// LoadLang reads the choice.
func (s *Service) LoadLang(ctx context.Context) error {
	c := lang.EN
	if err := s.store.Setting(ctx, keyLang, &c); err != nil {
		return err
	}
	if lang.Known(c) {
		s.lang.Store(c)
	}
	return nil
}

// SetLang changes and stores it.
func (s *Service) SetLang(ctx context.Context, c lang.Code) error {
	if err := s.store.SetSetting(ctx, keyLang, c); err != nil {
		return err
	}
	s.lang.Store(c)
	return nil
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
			err = lang.Errorf(nil, "dieser Weg ist nicht mehr eingerichtet")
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
			m.State, m.Error = store.MessageFailed, s.Lang().Err(err)
		default:
			m.Error, m.NextAt = s.Lang().Err(err), time.Now().Add(s.Waits[m.Tries-1])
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
	l := s.Lang()
	for _, c := range s.Channels {
		if c.Name() == channel {
			return s.send(ctx, c, l.T("phonehome: Test"), l.T("Das ist eine Testnachricht. Der Weg funktioniert."))
		}
	}
	return store.ErrNotFound
}
