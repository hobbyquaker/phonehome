package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/hobbyquaker/phonehome/internal/httpx"
	"github.com/hobbyquaker/phonehome/internal/store"
)

// The one account with a password of its own, for a house without an identity provider. The server only knows the hash, from a file.

const (
	// MinPassword and MaxPassword: bcrypt does not look at more than 72 bytes.
	MinPassword = 10
	MaxPassword = 72
	cost        = 12

	tryWindow = 15 * time.Minute
	triesEach = 5   // wrong passwords from one address in the window
	triesAll  = 100 // from everywhere: a stranger with many addresses, or a proxy that lets them make one up
	localSub  = "local:"
)

// HashPassword returns what belongs into the file.
func HashPassword(password string) (string, error) {
	if n := len([]rune(password)); n < MinPassword {
		return "", errors.New("the password needs at least 10 characters")
	}
	if len(password) > MaxPassword {
		return "", errors.New("the password may have 72 bytes at most")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	return string(h), err
}

// localSubject changes with the name and the password, so that a new one ends every session.
func localSubject(user, hash string) string {
	sum := sha256.Sum256([]byte(user + "\x00" + hash))
	return localSub + hex.EncodeToString(sum[:])
}

// limiter counts wrong passwords. A try counts from its beginning, so many at once get no further than one after the other.
type limiter struct {
	mu   sync.Mutex
	now  func() time.Time
	from map[string][]time.Time
}

// begin takes a try from the allowance of an address, or says how long to wait.
func (l *limiter) begin(from string) (wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now, all := l.now(), 0
	oldest := now
	for k, list := range l.from {
		for len(list) > 0 && now.Sub(list[0]) >= tryWindow {
			list = list[1:]
		}
		if len(list) == 0 {
			delete(l.from, k)
			continue
		}
		l.from[k] = list
		all += len(list)
		if list[0].Before(oldest) {
			oldest = list[0]
		}
	}
	if mine := l.from[from]; len(mine) >= triesEach {
		return tryWindow - now.Sub(mine[0])
	}
	if all >= triesAll {
		return tryWindow - now.Sub(oldest)
	}
	l.from[from] = append(l.from[from], now)
	return 0
}

// succeeded forgets the wrong tries of an address.
func (l *limiter) succeeded(from string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.from, from)
}

// source is where a request comes from. The server listens on the loopback address only, so the connection is always the reverse proxy; the
// last address in the header is the one the proxy has written itself. Without the header all share one allowance. IPv6 counts by /64.
func source(r *http.Request) string {
	list := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	text := strings.TrimSpace(list[len(list)-1])
	if h, _, err := net.SplitHostPort(text); err == nil {
		text = h
	}
	ip, err := netip.ParseAddr(strings.Trim(text, "[]"))
	if err != nil {
		return "unknown"
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		p, _ := ip.Prefix(64)
		return p.String()
	}
	return ip.String()
}

// handleMode tells the page which form to show.
func (s *Service) handleMode(w http.ResponseWriter, _ *http.Request) {
	mode := "oidc"
	if s.cfg.LoginUser != "" {
		mode = "password"
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"mode": mode})
}

func (s *Service) handlePassword(w http.ResponseWriter, r *http.Request) {
	if s.cfg.LoginUser == "" {
		httpx.WriteError(w, r, httpx.NotFound("Nicht gefunden."))
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := httpx.Decode(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	from := source(r)
	if wait := s.tries.begin(from); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		httpx.WriteError(w, r, httpx.TooMany("Zu viele Versuche. Bitte in %d Minuten noch einmal.", int(math.Ceil(wait.Minutes()))))
		return
	}
	// The name is no secret, but a wrong one takes as long as a wrong password.
	s.checking.Lock() // one at a time: each costs a quarter of a second of processor time
	right := bcrypt.CompareHashAndPassword([]byte(s.cfg.LoginHash), []byte(in.Password)) == nil
	s.checking.Unlock()
	name := subtle.ConstantTimeCompare([]byte(strings.TrimSpace(in.Username)), []byte(s.cfg.LoginUser)) == 1
	if !right || !name || len(in.Password) > MaxPassword {
		s.log.Warn("sign-in failed", "reason", "password", "from", from)
		// The name that was typed is not noted: people type their password there by mistake.
		if err := s.audit.Write("login_failed", "", map[string]any{"from": from}); err != nil {
			s.log.Error("audit log", "err", err)
		}
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusForbidden, Code: "password", Message: "Name oder Passwort ist falsch."})
		return
	}
	s.tries.succeeded(from)
	if err := s.audit.Write("login", s.cfg.LoginUser, map[string]any{"from": from}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	token, err := s.store.CreateSession(r.Context(), store.Identity{Subject: localSubject(s.cfg.LoginUser, s.cfg.LoginHash), Username: s.cfg.LoginUser, Name: s.cfg.LoginUser})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	http.SetCookie(w, s.cookie(s.cookieName(), token, "/", store.SessionLifetime))
	httpx.NoContent(w)
}
