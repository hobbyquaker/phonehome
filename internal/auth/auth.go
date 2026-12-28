// Package auth signs in, through OpenID Connect with a fixed list of accounts or with the one password, and guards the API.
// The development mode has no sign-in at all; config only allows it on a loopback address.
package auth

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hobbyquaker/phonehome/internal/audit"
	"github.com/hobbyquaker/phonehome/internal/config"
	"github.com/hobbyquaker/phonehome/internal/httpx"
	"github.com/hobbyquaker/phonehome/internal/store"
)

// Service holds the sign-in flow and the middleware.
type Service struct {
	cfg   *config.Config
	store *store.Store
	audit *audit.Log
	log   *slog.Logger
	http  *http.Client
	// SignedOut is called after a sign-out.
	SignedOut func(user string)

	tries    limiter
	checking sync.Mutex

	oidcMu    sync.Mutex
	oidc      *oidcClient
	oidcErr   error
	oidcErrAt time.Time
}

// New returns the service. The identity provider is contacted at the first sign-in, not here.
func New(cfg *config.Config, st *store.Store, al *audit.Log, log *slog.Logger) (*Service, error) {
	// Sessions of an older password end here, and all of them when the sign-in is by OpenID Connect now.
	keep := ""
	if cfg.LoginUser != "" {
		keep = localSubject(cfg.LoginUser, cfg.LoginHash)
	}
	if err := st.DropSessions(context.Background(), localSub, keep); err != nil {
		return nil, err
	}
	client, err := httpClient(cfg.OIDCCAFile)
	if err != nil {
		return nil, err
	}
	if cfg.Dev {
		log.Warn("!!! PH_DEV is on: there is NO SIGN-IN. Everybody on this machine can see everything. For development only. !!!")
	}
	return &Service{cfg: cfg, store: st, audit: al, log: log, http: client, SignedOut: func(string) {},
		tries: limiter{now: time.Now, from: map[string][]time.Time{}}}, nil
}

// Register adds the /auth/ routes.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/mode", s.handleMode)
	mux.HandleFunc("POST /auth/password", s.handlePassword)
	mux.HandleFunc("GET /auth/login", s.handleLogin)
	mux.HandleFunc("GET /auth/callback", s.handleCallback)
	mux.HandleFunc("POST /auth/logout", s.handleLogout)
}

type ctxKey struct{}

// User returns who is signed in; only valid behind RequireUser.
func User(ctx context.Context) *store.Identity {
	id, _ := ctx.Value(ctxKey{}).(*store.Identity)
	return id
}

// WithUser returns a context that carries who acts. For work the server does on behalf of a signed-in user outside
// of their request (the assistant checking a proposal); requests get it from RequireUser.
func WithUser(ctx context.Context, id *store.Identity) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

func (s *Service) cookieName() string {
	if s.cfg.SecureCookies() {
		return "__Host-ph_session" // the browser then refuses it from other hosts and without https
	}
	return "ph_session"
}

// allowed asks the fixed list. The subject never changes at the provider; the username may. With a password only sessions made with the present one count.
func (s *Service) allowed(id *store.Identity) bool {
	if s.cfg.LoginUser != "" {
		return id.Subject == localSubject(s.cfg.LoginUser, s.cfg.LoginHash)
	}
	return slices.Contains(s.cfg.Allowed, "sub:"+id.Subject) || (id.Username != "" && slices.Contains(s.cfg.Allowed, "user:"+id.Username))
}

func (s *Service) identify(r *http.Request) (*store.Identity, error) {
	if s.cfg.Dev {
		return &store.Identity{Subject: "dev", Username: "dev", Name: "Entwicklung"}, nil
	}
	c, err := r.Cookie(s.cookieName())
	if err != nil {
		return nil, store.ErrNotFound
	}
	id, err := s.store.Session(r.Context(), c.Value)
	if err != nil {
		return nil, err
	}
	if !s.allowed(id) { // the list may have become shorter since the sign-in
		return nil, store.ErrNotFound
	}
	return id, nil
}

// RequireUser answers 401 without a valid session of an allowed account.
func (s *Service) RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := s.identify(r)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				err = httpx.Unauthorized()
			}
			httpx.WriteError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
	})
}

// Alive reports whether the session of a long-running response still counts.
func (s *Service) Alive(r *http.Request) bool {
	_, err := s.identify(r.WithContext(context.WithoutCancel(r.Context())))
	return !errors.Is(err, store.ErrNotFound)
}

// Protect checks what every request must fulfil: it is addressed to our own name (against DNS rebinding), and
// whatever changes something comes from our own page (against CSRF).
func (s *Service) Protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.ownHost(r.Host) {
			httpx.WriteError(w, r, &httpx.Error{Status: http.StatusMisdirectedRequest, Code: httpx.CodeForbidden,
				Message: "Dieser Name gehört nicht zu diesem Dienst (PH_BASE_URL)."})
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		default:
			if !s.sameOrigin(r) {
				httpx.WriteError(w, r, httpx.Forbidden("Abgelehnt: Die Anfrage kommt nicht von dieser Seite."))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) ownHost(host string) bool {
	if base, err := url.Parse(s.cfg.BaseURL); err == nil && strings.EqualFold(host, base.Host) {
		return true
	}
	if !s.cfg.Dev {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func (s *Service) sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	return r.Header.Get("Origin") == s.cfg.BaseURL
}

func (s *Service) cookie(name, value, path string, maxAge time.Duration) *http.Cookie {
	c := &http.Cookie{Name: name, Value: value, Path: path, MaxAge: int(maxAge / time.Second),
		HttpOnly: true, Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode}
	if value == "" {
		c.MaxAge = -1
	}
	return c
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) {
	if id, err := s.identify(r); err == nil {
		s.SignedOut(id.Username)
	}
	if c, err := r.Cookie(s.cookieName()); err == nil {
		if err := s.store.DeleteSession(r.Context(), c.Value); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	http.SetCookie(w, s.cookie(s.cookieName(), "", "/", 0))
	httpx.NoContent(w)
}
