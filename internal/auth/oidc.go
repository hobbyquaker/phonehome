package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/hobbyquaker/phonehome/internal/store"
)

const (
	flowCookie = "ph_oidc" // the state of one sign-in attempt
	flowTTL    = 10 * time.Minute
	// How long a failed discovery is remembered, so that visitors do not each wait for the timeout.
	discoveryRetryAfter = 10 * time.Second
)

type oidcClient struct {
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
	oauth    oauth2.Config
}

// httpClient uses the system's certificates, plus those of a file if one is given.
func httpClient(caFile string) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if caFile != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			return nil, err
		}
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s: no certificate in it", caFile)
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: tr}, nil
}

func (s *Service) client() (*oidcClient, error) {
	s.oidcMu.Lock()
	defer s.oidcMu.Unlock()
	if s.oidc != nil {
		return s.oidc, nil
	}
	if s.oidcErr != nil && time.Since(s.oidcErrAt) < discoveryRetryAfter {
		return nil, s.oidcErr
	}
	// The provider keeps this context to fetch its keys later, so it must not be a request's.
	provider, err := oidc.NewProvider(oidc.ClientContext(context.Background(), s.http), s.cfg.OIDCIssuer)
	if err != nil {
		s.oidcErr, s.oidcErrAt = fmt.Errorf("oidc discovery at %s: %w", s.cfg.OIDCIssuer, err), time.Now()
		return nil, s.oidcErr
	}
	s.oidc = &oidcClient{
		provider: provider,
		verifier: provider.Verifier(&oidc.Config{ClientID: s.cfg.OIDCClientID}),
		oauth: oauth2.Config{ClientID: s.cfg.OIDCClientID, ClientSecret: s.cfg.OIDCClientSecret, Endpoint: provider.Endpoint(),
			RedirectURL: s.cfg.BaseURL + "/auth/callback", Scopes: []string{oidc.ScopeOpenID, "profile"}},
	}
	return s.oidc, nil
}

type flowState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
}

func randomString() string {
	b := make([]byte, 24)
	rand.Read(b) //nolint:errcheck // never fails since Go 1.24
	return base64.RawURLEncoding.EncodeToString(b)
}

// loginFailed goes back to the page, which has a sentence for each code.
func (s *Service) loginFailed(w http.ResponseWriter, r *http.Request, code string, err error) {
	s.log.Warn("sign-in failed", "reason", code, "err", err)
	http.Redirect(w, r, "/?login_error="+url.QueryEscape(code), http.StatusSeeOther)
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Dev || s.cfg.LoginUser != "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	c, err := s.client()
	if err != nil {
		s.loginFailed(w, r, "unavailable", err)
		return
	}
	flow := flowState{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier()}
	raw, _ := json.Marshal(flow)
	http.SetCookie(w, s.cookie(flowCookie, base64.RawURLEncoding.EncodeToString(raw), "/auth", flowTTL))
	http.Redirect(w, r, c.oauth.AuthCodeURL(flow.State, oidc.Nonce(flow.Nonce), oauth2.S256ChallengeOption(flow.Verifier)), http.StatusFound)
}

func (s *Service) handleCallback(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Dev || s.cfg.LoginUser != "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	var flow flowState
	fc, err := r.Cookie(flowCookie)
	if err == nil {
		var raw []byte
		if raw, err = base64.RawURLEncoding.DecodeString(fc.Value); err == nil {
			err = json.Unmarshal(raw, &flow)
		}
	}
	http.SetCookie(w, s.cookie(flowCookie, "", "/auth", 0)) // one attempt per cookie
	q := r.URL.Query()
	if err != nil || flow.State == "" || subtle.ConstantTimeCompare([]byte(flow.State), []byte(q.Get("state"))) != 1 {
		s.loginFailed(w, r, "state", err)
		return
	}
	if e := q.Get("error"); e != "" {
		s.loginFailed(w, r, "denied", fmt.Errorf("%s: %s", e, q.Get("error_description")))
		return
	}
	c, err := s.client()
	if err != nil {
		s.loginFailed(w, r, "unavailable", err)
		return
	}
	id, err := s.exchange(r.Context(), c, q.Get("code"), flow)
	if err != nil {
		code := "failed"
		if errors.Is(err, errSharedSecretSignature) {
			code = "signing_key"
		}
		s.loginFailed(w, r, code, err)
		return
	}
	if !s.allowed(id) {
		if err := s.audit.Write("login_denied", id.Username, map[string]any{"subject": id.Subject}); err != nil {
			s.log.Error("audit log", "err", err)
		}
		s.loginFailed(w, r, "not_allowed", fmt.Errorf("account not in PH_ALLOWED_ACCOUNTS: sub:%s user:%s", id.Subject, id.Username))
		return
	}
	if err := s.audit.Write("login", id.Username, map[string]any{"subject": id.Subject}); err != nil {
		s.loginFailed(w, r, "internal", err)
		return
	}
	token, err := s.store.CreateSession(r.Context(), *id)
	if err != nil {
		s.loginFailed(w, r, "internal", err)
		return
	}
	http.SetCookie(w, s.cookie(s.cookieName(), token, "/", store.SessionLifetime))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// errSharedSecretSignature: the provider signed with the client secret (HS256) because no signing key is selected.
// Such tokens stay refused; the page says which setting is missing.
var errSharedSecretSignature = errors.New("the identity provider signs with a shared secret, select a signing key on the provider")

func tokenAlg(jwt string) string {
	head, _, _ := strings.Cut(jwt, ".")
	raw, err := base64.RawURLEncoding.DecodeString(head)
	if err != nil {
		return ""
	}
	var h struct {
		Alg string `json:"alg"`
	}
	json.Unmarshal(raw, &h) //nolint:errcheck // empty is the answer then
	return h.Alg
}

func (s *Service) exchange(ctx context.Context, c *oidcClient, code string, flow flowState) (*store.Identity, error) {
	if code == "" {
		return nil, errors.New("no code in the callback")
	}
	ctx = oidc.ClientContext(ctx, s.http)
	token, err := c.oauth.Exchange(ctx, code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return nil, fmt.Errorf("code exchange: %w", err)
	}
	rawID, _ := token.Extra("id_token").(string)
	if rawID == "" {
		return nil, errors.New("the token response has no id_token")
	}
	idToken, err := c.verifier.Verify(ctx, rawID)
	if err != nil {
		if alg := tokenAlg(rawID); strings.HasPrefix(alg, "HS") {
			return nil, fmt.Errorf("id token: %w (%s): %w", errSharedSecretSignature, alg, err)
		}
		return nil, fmt.Errorf("id token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(flow.Nonce)) != 1 {
		return nil, errors.New("id token: nonce mismatch")
	}
	var claims struct {
		Name     string `json:"name"`
		Username string `json:"preferred_username"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return nil, fmt.Errorf("id token claims: %w", err)
	}
	if claims.Username == "" {
		// Some providers keep the profile out of the ID token.
		if info, err := c.provider.UserInfo(ctx, oauth2.StaticTokenSource(token)); err == nil && info.Subject == idToken.Subject {
			info.Claims(&claims) //nolint:errcheck // best effort
		}
	}
	if claims.Name == "" {
		claims.Name = claims.Username
	}
	if claims.Name == "" {
		claims.Name = idToken.Subject
	}
	if claims.Username == "" {
		// Only a label for the log. With the prefix it can never match a "user:" entry of the list.
		claims.Username = "sub:" + idToken.Subject
	}
	return &store.Identity{Subject: idToken.Subject, Username: claims.Username, Name: claims.Name}, nil
}
