package netbox

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/store"
)

// Env is what the environment of the server says. A connection there, and roles there, win over the page.
type Env struct {
	URL, Token string
	CA         []byte            // PEM
	Roles      map[string]string // role in lower case → kind of device
}

// Connection is how NetBox is reached. As a setting of the page it lies in the database, the token included.
type Connection struct {
	On    bool   `json:"on"`
	URL   string `json:"url"`
	Token string `json:"token"`
	CA    string `json:"ca"` // PEM, in addition to the authorities of the system
}

const (
	keyConnection = "netbox"
	keyRoles      = "netbox_roles"
	every         = 15 * time.Minute
	// A test or a change waits for a person in front of the page, so it has less time than the reading in the background.
	patience = 45 * time.Second
)

type state struct {
	Base    string    `json:"base"` // the server it comes from
	At      time.Time `json:"at"`
	Entries []Entry   `json:"entries"`
}

// Service keeps the settings, reads NetBox now and then, and remembers what it last said.
type Service struct {
	store *store.Store
	log   *slog.Logger
	cache string // the file that keeps the last answer over a restart
	// FixedConnection and FixedRoles: set in the environment, the page only shows them.
	FixedConnection, FixedRoles bool

	mu    sync.Mutex
	conn  Connection
	turn  int // counts changes of the connection, so that an answer to an older one is thrown away
	roles map[string]string
	data  state
	err   error
}

// Open reads the settings and the last answer.
func Open(ctx context.Context, st *store.Store, env Env, cache string, log *slog.Logger) (*Service, error) {
	s := &Service{store: st, log: log, cache: cache, FixedConnection: env.URL != "", FixedRoles: len(env.Roles) > 0, roles: map[string]string{}}
	if s.FixedConnection {
		s.conn = Connection{On: true, URL: env.URL, Token: env.Token, CA: string(env.CA)}
		if _, err := newClient(env.URL, env.Token, env.CA); err != nil {
			return nil, err
		}
	} else if err := st.Setting(ctx, keyConnection, &s.conn); err != nil {
		return nil, err
	}
	if s.FixedRoles {
		s.roles = env.Roles
	} else if err := st.Setting(ctx, keyRoles, &s.roles); err != nil {
		return nil, err
	}
	if raw, err := os.ReadFile(cache); err == nil && s.conn.On {
		var d state
		if json.Unmarshal(raw, &d) == nil && d.Base == s.conn.URL {
			s.data = d
		}
	}
	return s, nil
}

// Entries returns what is known, when it was read, and the error if the last reading failed.
func (s *Service) Entries() ([]Entry, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.Entries, s.data.At, s.err
}

// Roles returns which kind of device a role stands for.
func (s *Service) Roles() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{} // never nil
	maps.Copy(out, s.roles)
	return out
}

// Public is the connection as the page may see it.
type Public struct {
	On       bool   `json:"on"`
	URL      string `json:"url"`
	CA       string `json:"ca"`
	HasToken bool   `json:"has_token"` // never the token itself
}

// Connection returns the settings without the token.
func (s *Service) Connection() Public {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Public{s.conn.On, s.conn.URL, s.conn.CA, s.conn.Token != ""}
}

// Refresh reads everything again. On failure the older answer stays.
func (s *Service) Refresh(ctx context.Context) error {
	s.mu.Lock()
	conn, turn := s.conn, s.turn
	s.mu.Unlock()
	if !conn.On {
		return nil
	}
	c, err := newClient(conn.URL, conn.Token, []byte(conn.CA))
	var entries []Entry
	if err == nil {
		entries, err = c.read(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if turn != s.turn {
		return nil // somebody has changed the connection in the meantime
	}
	if s.err = err; err != nil {
		return err
	}
	s.keep(entries)
	return nil
}

func (s *Service) keep(entries []Entry) {
	s.data = state{s.conn.URL, time.Now().UTC(), entries}
	if raw, err := json.Marshal(s.data); err == nil {
		os.WriteFile(s.cache, raw, 0o600) //nolint:errcheck // only for the next start
	}
}

// Run reads NetBox now and every quarter of an hour, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.Refresh(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("netbox", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Field is an error that belongs to one field of the form.
type Field struct{ Name, Text string }

func (f *Field) Error() string { return f.Name + ": " + lang.EN.T(f.Text) }

func field(name, text string) error { return &Field{name, text} }

var tokenForm = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{8,200}$`)

// Check completes and checks what somebody typed in. An empty token means the stored one, but only for the address it was entered for: else
// whoever sits in front of a page that is signed in could have it sent to a machine of their own.
func (s *Service) Check(c Connection) (Connection, error) {
	c.URL = strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(c.URL), "/"), "/api")
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(c.URL) > 300 {
		return c, field("url", "Die Adresse muss mit http:// oder https:// beginnen, zum Beispiel https://netbox.example.org.")
	}
	s.mu.Lock()
	old := s.conn
	s.mu.Unlock()
	if c.Token = strings.TrimSpace(c.Token); c.Token == "" {
		if old.Token == "" {
			return c, field("token", "Bitte das Token eingeben.")
		}
		if old.URL != c.URL {
			return c, field("token", "Bitte das Token neu eingeben: Das gespeicherte gilt nur für die bisherige Adresse.")
		}
		c.Token = old.Token
	} else if !tokenForm.MatchString(c.Token) {
		return c, field("token", "Das sieht nicht wie ein Token aus. Es besteht nur aus Buchstaben, Ziffern und wenigen Zeichen, ohne Leerzeichen.")
	}
	if c.CA = strings.TrimSpace(c.CA); c.CA != "" {
		// The page shows it again, so nothing but certificates may get in.
		var clean strings.Builder
		for rest := []byte(c.CA); ; {
			var b *pem.Block
			if b, rest = pem.Decode(rest); b == nil {
				break
			}
			if strings.Contains(b.Type, "PRIVATE KEY") {
				return c, field("ca", "Das ist ein geheimer Schlüssel. Hierher gehört nur das Zertifikat der CA.")
			}
			if b.Type == "CERTIFICATE" {
				clean.Write(pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: b.Bytes}))
			}
		}
		if _, err := newClient(c.URL, c.Token, []byte(clean.String())); err != nil || clean.Len() == 0 {
			return c, field("ca", "Das ist kein Zertifikat. Es beginnt mit -----BEGIN CERTIFICATE-----.")
		}
		c.CA = clean.String()
	}
	return c, nil
}

// Try reads everything over a connection that came through Check, without storing anything.
func Try(ctx context.Context, c Connection) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	cl, err := newClient(c.URL, c.Token, []byte(c.CA))
	if err != nil {
		return nil, err
	}
	return cl.read(ctx)
}

// Use stores a connection together with what was just read over it.
func (s *Service) Use(ctx context.Context, c Connection, entries []Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.SetSetting(ctx, keyConnection, c); err != nil {
		return err
	}
	s.conn, s.turn, s.err = c, s.turn+1, nil
	s.keep(entries)
	return nil
}

// Off stops reading and forgets what NetBox said. The connection stays for the next time, unless forget is true.
func (s *Service) Off(ctx context.Context, forget bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.conn
	if c.On = false; forget {
		c = Connection{}
	}
	if err := s.store.SetSetting(ctx, keyConnection, c); err != nil {
		return err
	}
	s.conn, s.turn, s.err, s.data = c, s.turn+1, nil, state{}
	if err := os.Remove(s.cache); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Stored returns the connection with its token, for the next Try.
func (s *Service) Stored() Connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn
}

// SetRoles stores which kind of device a role stands for.
func (s *Service) SetRoles(ctx context.Context, roles map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.SetSetting(ctx, keyRoles, roles); err != nil {
		return err
	}
	s.roles = roles
	return nil
}
