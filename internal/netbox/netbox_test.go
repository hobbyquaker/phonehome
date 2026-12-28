package netbox

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	stdlog "log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hobbyquaker/phonehome/internal/db"
	"github.com/hobbyquaker/phonehome/internal/store"
)

func TestRead(t *testing.T) {
	broken := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Token t0ken" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		if broken {
			fmt.Fprint(w, "<html>")
			return
		}
		first := r.URL.Query().Get("offset") == "0"
		switch {
		case r.URL.Path == "/api/dcim/devices/" && first:
			fmt.Fprint(w, `{"count":201,"results":[`)
			for i := range 200 {
				fmt.Fprintf(w, `{"id":%d,"name":null},`, 1000+i)
			}
			fmt.Fprint(w, `{"id":999,"name":"tv","location":{"name":"Attic"},"device_type":{"model":"X1","manufacturer":{"name":"Example"}}}]}`)
		case r.URL.Path == "/api/dcim/devices/":
			fmt.Fprint(w, `{"count":0,"results":[]}`)
		case r.URL.Path == "/api/virtualization/virtual-machines/":
			fmt.Fprint(w, `{"count":2,"results":[{"id":1,"name":"web","role":{"name":"Server"},"primary_ip4":{"address":"192.0.2.8/24"}},{"id":2,"name":"old","device_role":{"name":"Alt"}}]}`)
		case r.URL.Path == "/api/virtualization/interfaces/":
			fmt.Fprint(w, `{"count":3,"results":[{"virtual_machine":{"id":1},"mac_address":"00:00:5E:00:53:01","mac_addresses":[{"mac_address":"00:00:5E:00:53:01"},{"mac_address":"00:00:5E:00:53:02"}]},
				{"virtual_machine":{"id":2},"mac_address":null},{"virtual_machine":{"id":77},"mac_address":"00:00:5E:00:53:09"}]}`)
		default:
			fmt.Fprint(w, `{"count":0,"results":[]}`)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	cache, st, log := filepath.Join(dir, "netbox.json"), newStore(t), slog.New(slog.NewTextHandler(io.Discard, nil))
	env := Env{URL: srv.URL, Token: "t0ken", Roles: map[string]string{"tv": "tv"}}
	c, err := Open(context.Background(), st, env, cache, log)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	list, _, _ := c.Entries()
	if len(list) != 3 || list[2].Hardware != "Example X1" || list[2].Location != "Attic" || list[0].Hardware != "" || list[0].Role != "Server" || list[0].IP != "192.0.2.8" || len(list[0].MACs) != 2 || list[1].Role != "Alt" {
		t.Errorf("%+v", list)
	}
	broken = true
	if c.Refresh(context.Background()) == nil {
		t.Error("garbage is no answer")
	}
	if list, _, err := c.Entries(); len(list) != 3 || err == nil {
		t.Error("the old answer stays, with the error")
	}
	again, _ := Open(context.Background(), st, env, cache, log)
	if list, _, _ := again.Entries(); len(list) != 3 || !again.FixedConnection || !again.FixedRoles {
		t.Error("the answer does not survive a restart")
	}
	if other, _ := Open(context.Background(), st, Env{URL: "https://other.example.org", Token: "t"}, cache, log); len(other.data.Entries) != 0 {
		t.Error("the answer of another server")
	}
}

func newStore(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return store.New(d)
}

func open(t *testing.T) (*Service, *store.Store, string) {
	st, cache := newStore(t), filepath.Join(t.TempDir(), "netbox.json")
	s, err := Open(context.Background(), st, Env{}, cache, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s, st, cache
}

const secret = "0123456789abcdef0123456789abcdef01234567"

func TestCheck(t *testing.T) {
	s, _, _ := open(t)
	good := Connection{URL: "https://netbox.example.org/", Token: secret}
	c, err := s.Check(good)
	if err != nil || c.URL != "https://netbox.example.org" {
		t.Fatal(c, err)
	}
	if c, err = s.Check(Connection{URL: " https://netbox.example.org/sub/api/ ", Token: secret}); err != nil || c.URL != "https://netbox.example.org/sub" {
		t.Error(c, err)
	}
	if _, err := s.Check(Connection{URL: good.URL}); err == nil {
		t.Error("no token at all")
	}
	c.On, c.URL = true, "https://netbox.example.org"
	if err := s.Use(context.Background(), c, nil); err != nil {
		t.Fatal(err)
	}
	if c, err := s.Check(Connection{URL: good.URL}); err != nil || c.Token != secret {
		t.Error("the stored token is not used for its own address", err)
	}
	for name, c := range map[string]struct {
		c     Connection
		field string
	}{
		"another address":           {Connection{URL: "https://evil.example.org"}, "token"},
		"the same without TLS":      {Connection{URL: "http://netbox.example.org"}, "token"},
		"another port":              {Connection{URL: "https://netbox.example.org:8443"}, "token"},
		"another path":              {Connection{URL: "https://netbox.example.org/x"}, "token"},
		"no scheme":                 {Connection{URL: "netbox.example.org", Token: secret}, "url"},
		"a file":                    {Connection{URL: "file:///etc/passwd", Token: secret}, "url"},
		"a password in the address": {Connection{URL: "https://a:b@netbox.example.org", Token: secret}, "url"},
		"a query":                   {Connection{URL: "https://netbox.example.org/?a=b", Token: secret}, "url"},
		"a line break":              {Connection{URL: good.URL, Token: "0123456789\r\nX-Evil: 1"}, "token"},
		"no certificate":            {Connection{URL: good.URL, Token: secret, CA: "hello"}, "ca"},
		"a private key":             {Connection{URL: good.URL, Token: secret, CA: "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"}, "ca"},
	} {
		_, err := s.Check(c.c)
		var f *Field
		if !errors.As(err, &f) || f.Name != c.field {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the token is in the message", name)
		}
	}
}

func TestFailures(t *testing.T) {
	answer := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "https://evil.example.org/")
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		}
	}
	for name, c := range map[string]struct {
		h    http.HandlerFunc
		want string
	}{
		"wrong token":     {answer(403, `{"detail":"Invalid token"}`), "refuses the token"},
		"401":             {answer(401, ``), "refuses the token"},
		"may not read":    {answer(403, `{"detail":"You do not have permission to perform this action."}`), "may not read “virtualization/virtual-machines”"},
		"not a NetBox":    {answer(404, `x`), "no NetBox at this address"},
		"another program": {answer(200, `<html>`), "something unreadable"},
		"redirect":        {answer(302, ``), "redirects"},
		"broken":          {answer(500, ``), "answers with 500"},
	} {
		srv := httptest.NewServer(c.h)
		_, err := Try(context.Background(), Connection{URL: srv.URL, Token: secret})
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", name, err)
		}
	}
	gone := httptest.NewServer(answer(200, ``))
	gone.Close()
	if _, err := Try(context.Background(), Connection{URL: gone.URL, Token: secret}); err == nil || !strings.Contains(err.Error(), "Nobody accepts connections") {
		t.Error(err)
	}
	plain := httptest.NewServer(answer(200, ``))
	defer plain.Close()
	if _, err := Try(context.Background(), Connection{URL: strings.Replace(plain.URL, "http:", "https:", 1), Token: secret}); err == nil || !strings.Contains(err.Error(), "HTTPS is not spoken") {
		t.Error(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	if _, err := Try(ctx, Connection{URL: slow.URL, Token: secret}); err == nil || !strings.Contains(err.Error(), "in time") {
		t.Error(err)
	}
}

func TestCA(t *testing.T) {
	word := ""
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		word = r.Header.Get("Authorization")
		fmt.Fprint(w, `{"count":0,"results":[]}`)
	}))
	srv.Config.ErrorLog = stdlog.New(io.Discard, "", 0)
	srv.StartTLS()
	defer srv.Close()
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	c := Connection{URL: srv.URL, Token: "nbt_abc.def0123"}
	if _, err := Try(context.Background(), c); err == nil || !strings.Contains(err.Error(), "does not trust") || word != "" {
		t.Error("an unknown CA:", err, word)
	}
	c.CA = ca
	if _, err := Try(context.Background(), c); err != nil || word != "Bearer nbt_abc.def0123" {
		t.Error(err, word)
	}
	c.URL = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	if _, err := Try(context.Background(), c); err == nil || !strings.Contains(err.Error(), "another name") {
		t.Error(err)
	}
}

func TestSettingsStay(t *testing.T) {
	ctx := context.Background()
	s, st, cache := open(t)
	if err := errors.Join(s.Use(ctx, Connection{On: true, URL: "https://netbox.example.org", Token: secret}, []Entry{{ID: 1, Name: "tv", Role: "TV"}}), s.SetRoles(ctx, map[string]string{"tv": "tv"})); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(cache); err != nil || info.Mode().Perm() != 0o600 {
		t.Error(info, err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	again, err := Open(ctx, st, Env{}, cache, log)
	if err != nil {
		t.Fatal(err)
	}
	if list, _, _ := again.Entries(); len(list) != 1 || again.Roles()["tv"] != "tv" || again.Stored().Token != secret {
		t.Error("lost over a restart")
	}
	if raw, _ := json.Marshal(again.Connection()); strings.Contains(string(raw), secret) || !strings.Contains(string(raw), `"has_token":true`) {
		t.Errorf("%s", raw)
	}
	// The environment wins, and gives back what it covered.
	fixed, _ := Open(ctx, st, Env{URL: "https://other.example.org", Token: "x"}, cache, log)
	if !fixed.FixedConnection || fixed.FixedRoles || fixed.Stored().URL != "https://other.example.org" || fixed.Roles()["tv"] != "tv" {
		t.Error("environment")
	}
	if err := s.Off(ctx, false); err != nil {
		t.Fatal(err)
	}
	if list, _, _ := s.Entries(); len(list) != 0 || s.Stored().Token != secret || s.Connection().On {
		t.Error("switched off")
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Error("the last answer is still there")
	}
	if err := s.Off(ctx, true); err != nil || s.Stored() != (Connection{}) {
		t.Error("forgotten", err)
	}
	var c Connection
	if st.Setting(ctx, "netbox", &c); c.Token != "" { //nolint:errcheck
		t.Error("the token is still stored")
	}
}

// An answer over the old connection must not count after a change.
func TestLateAnswer(t *testing.T) {
	ctx := context.Background()
	s, _, cache := open(t)
	began, go_ := make(chan bool, 9), make(chan bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		began <- true
		<-go_
		fmt.Fprint(w, `{"count":1,"results":[{"id":1,"name":"late"}]}`)
	}))
	defer srv.Close()
	s.Use(ctx, Connection{On: true, URL: srv.URL, Token: secret}, nil) //nolint:errcheck
	done := make(chan error)
	go func() { done <- s.Refresh(ctx) }()
	<-began
	if err := s.Off(ctx, true); err != nil {
		t.Fatal(err)
	}
	close(go_)
	if err := <-done; err != nil {
		t.Error(err)
	}
	if list, _, _ := s.Entries(); len(list) != 0 {
		t.Error("it counted")
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Error("it was written")
	}
}
