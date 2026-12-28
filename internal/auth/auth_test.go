package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/hobbyquaker/phonehome/internal/audit"
	"github.com/hobbyquaker/phonehome/internal/config"
	"github.com/hobbyquaker/phonehome/internal/db"
	"github.com/hobbyquaker/phonehome/internal/store"
)

// issuer is an identity provider that signs in whoever is set, without asking.
type issuer struct {
	*httptest.Server
	key           *rsa.PrivateKey
	sub, username string
	nonce, change string
	hmac          bool // sign with the client secret, like a provider without a signing key
	wrongNonce    bool
	wrongAudience bool
	refuse        bool
}

func newIssuer(t *testing.T) *issuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	i := &issuer{key: key, sub: "u-1", username: "me"}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v) //nolint:errcheck
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"issuer": i.URL, "authorization_endpoint": i.URL + "/authorize", "token_endpoint": i.URL + "/token", "jwks_uri": i.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), KeyID: "k", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		i.nonce, i.change = q.Get("nonce"), q.Get("code_challenge")
		back := url.Values{"state": {q.Get("state")}, "code": {"c0de"}}
		if i.refuse {
			back = url.Values{"state": {q.Get("state")}, "error": {"access_denied"}}
		}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if !ok || id != "client" || secret != "s3cret" || r.FormValue("code") != "c0de" || base64.RawURLEncoding.EncodeToString(sum[:]) != i.change {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		claims := map[string]any{"iss": i.URL, "aud": "client", "sub": i.sub, "nonce": i.nonce, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
			"name": "Me Myself", "preferred_username": i.username}
		if i.wrongNonce {
			claims["nonce"] = "other"
		}
		if i.wrongAudience {
			claims["aud"] = "other"
		}
		signKey := jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k"}}
		if i.hmac {
			signKey = jose.SigningKey{Algorithm: jose.HS256, Key: []byte(strings.Repeat("s3cret", 8))}
		}
		signer, err := jose.NewSigner(signKey, nil)
		if err != nil {
			t.Error(err)
			return
		}
		raw, _ := json.Marshal(claims)
		sig, _ := signer.Sign(raw)
		token, _ := sig.CompactSerialize()
		reply(w, map[string]any{"access_token": "a", "token_type": "Bearer", "id_token": token})
	})
	i.Server = httptest.NewServer(mux)
	t.Cleanup(i.Close)
	return i
}

type fixture struct {
	s     *Service
	st    *store.Store
	t     *testing.T
	is    *issuer
	cfg   *config.Config
	srv   *httptest.Server
	audit string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, is: newIssuer(t)}
	dir := t.TempDir()
	database, err := db.Open(context.Background(), filepath.Join(dir, "db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	f.audit = filepath.Join(dir, "audit.log")
	al, err := audit.Open(f.audit)
	if err != nil {
		t.Fatal(err)
	}
	f.cfg = &config.Config{OIDCIssuer: f.is.URL, OIDCClientID: "client", OIDCClientSecret: "s3cret", Allowed: []string{"sub:u-1", "user:friend"}}
	f.st = store.New(database)
	s, err := New(f.cfg, f.st, al, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	f.s = s
	mux := http.NewServeMux()
	s.Register(mux)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "page "+r.URL.RawQuery) }) //nolint:errcheck
	mux.Handle("/api/", s.RequireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, User(r.Context()).Username) //nolint:errcheck
	})))
	f.srv = httptest.NewServer(s.Protect(mux))
	t.Cleanup(f.srv.Close)
	f.cfg.BaseURL = f.srv.URL
	return f
}

func (f *fixture) browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func (f *fixture) get(c *http.Client, path string) (int, string) {
	f.t.Helper()
	resp, err := c.Get(f.srv.URL + path)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestSignIn(t *testing.T) {
	f := newFixture(t)
	c := f.browser()
	if code, _ := f.get(c, "/api/x"); code != 401 {
		t.Fatal("open without a sign-in", code)
	}
	if code, body := f.get(c, "/auth/login"); code != 200 || body != "page " {
		t.Fatal(code, body)
	}
	if code, body := f.get(c, "/api/x"); code != 200 || body != "me" {
		t.Fatal(code, body)
	}
	// Off the list: the session ends with the next request.
	f.cfg.Allowed = []string{"sub:somebody"}
	if code, _ := f.get(c, "/api/x"); code != 401 {
		t.Error("a session outlives the list", code)
	}
	f.cfg.Allowed = []string{"user:me"}
	req, _ := http.NewRequest("POST", f.srv.URL+"/auth/logout", nil)
	req.Header.Set("Origin", f.srv.URL)
	if resp, err := c.Do(req); err != nil || resp.StatusCode != 204 {
		t.Fatal(resp, err)
	}
	if code, _ := f.get(c, "/api/x"); code != 401 {
		t.Error("still signed in after signing out", code)
	}
}

func TestSignInRefused(t *testing.T) {
	for _, c := range []struct {
		name, code string
		set        func(*fixture)
	}{
		{"an account that is not on the list", "not_allowed", func(f *fixture) { f.is.sub, f.is.username = "u-2", "stranger" }},
		{"a username that looks like the subject of another", "not_allowed", func(f *fixture) { f.is.sub, f.is.username = "u-2", "u-1" }},
		{"a subject that looks like the username of another", "not_allowed", func(f *fixture) { f.is.sub, f.is.username = "friend", "" }},
		{"refused by the provider", "denied", func(f *fixture) { f.is.refuse = true }},
		{"signed with the shared secret", "signing_key", func(f *fixture) { f.is.hmac = true }},
		{"wrong nonce", "failed", func(f *fixture) { f.is.wrongNonce = true }},
		{"token for another program", "failed", func(f *fixture) { f.is.wrongAudience = true }},
		{"wrong client secret", "failed", func(f *fixture) { f.cfg.OIDCClientSecret = "x" }},
		{"provider down", "unavailable", func(f *fixture) { f.is.Close() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			c.set(f)
			b := f.browser()
			if _, body := f.get(b, "/auth/login"); body != "page login_error="+c.code {
				t.Error(body)
			}
			if code, _ := f.get(b, "/api/x"); code != 401 {
				t.Error("signed in anyway", code)
			}
			raw, _ := os.ReadFile(f.audit)
			if (c.code == "not_allowed") != strings.Contains(string(raw), "login_denied") {
				t.Errorf("audit log: %s", raw)
			}
		})
	}
}

func TestCallbackNeedsItsOwnState(t *testing.T) {
	f := newFixture(t)
	for _, path := range []string{"/auth/callback?code=c0de&state=", "/auth/callback?code=c0de&state=x"} {
		if _, body := f.get(f.browser(), path); body != "page login_error=state" {
			t.Error(body)
		}
	}
}

func TestProtect(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct {
		name, host, site, origin string
		want                     int
	}{
		{"own page", "", "same-origin", "", 204},
		{"own page, older browser", "", "", f.srv.URL, 204},
		{"another page", "", "cross-site", "", 403},
		{"another port of the same host", "", "same-site", f.srv.URL, 403},
		{"typed in", "", "none", "", 403},
		{"another origin", "", "", "https://evil.example.org", 403},
		{"no headers at all", "", "", "", 403},
		{"another name for this address", "evil.example.org", "same-origin", "", 421},
	} {
		req, _ := http.NewRequest("POST", f.srv.URL+"/auth/logout", nil)
		if c.host != "" {
			req.Host = c.host
		}
		for k, v := range map[string]string{"Sec-Fetch-Site": c.site, "Origin": c.origin} {
			if v != "" {
				req.Header.Set(k, v)
			}
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.name, resp.StatusCode, c.want)
		}
	}
}

func TestSecureCookie(t *testing.T) {
	s := &Service{cfg: &config.Config{BaseURL: "https://phonehome.example.org"}}
	c := s.cookie(s.cookieName(), "x", "/", time.Hour)
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || !strings.HasPrefix(c.Name, "__Host-") {
		t.Errorf("%+v", c)
	}
}
