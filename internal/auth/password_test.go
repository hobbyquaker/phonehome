package auth

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/hobbyquaker/phonehome/internal/store"
)

const right = "correct horse battery"

func passwordFixture(t *testing.T) *fixture {
	f := newFixture(t)
	h, err := bcrypt.GenerateFromPassword([]byte(right), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	f.cfg.LoginUser, f.cfg.LoginHash, f.cfg.OIDCIssuer, f.cfg.Allowed = "me", string(h), "", nil
	return f
}

func (f *fixture) signIn(c *http.Client, user, password, from string) (*http.Response, string) {
	f.t.Helper()
	req, _ := http.NewRequest("POST", f.srv.URL+"/auth/password", strings.NewReader(fmt.Sprintf(`{"username":%q,"password":%q}`, user, password)))
	req.Header.Set("Origin", f.srv.URL)
	req.Header.Set("Content-Type", "application/json")
	if from != "" {
		req.Header.Set("X-Forwarded-For", from)
	}
	res, err := c.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res, string(raw)
}

func TestPassword(t *testing.T) {
	f := passwordFixture(t)
	c := f.browser()
	if _, body := f.get(c, "/auth/mode"); !strings.Contains(body, "password") {
		t.Error(body)
	}
	for _, x := range [][2]string{{"me", "wrong"}, {"you", right}, {"", ""}, {"ME", right}} {
		if res, body := f.signIn(c, x[0], x[1], "192.0.2."+fmt.Sprint(len(x[0])+len(x[1]))); res.StatusCode != 403 || len(res.Cookies()) != 0 || !strings.Contains(body, "name or the password") {
			t.Error(x, res.StatusCode, body)
		}
	}
	if code, _ := f.get(c, "/api/x"); code != 401 {
		t.Error("in without the password", code)
	}
	res, _ := f.signIn(c, "me", right, "192.0.2.1")
	if res.StatusCode != 204 || len(res.Cookies()) != 1 || !res.Cookies()[0].HttpOnly {
		t.Fatal(res.StatusCode, res.Cookies())
	}
	if code, body := f.get(c, "/api/x"); code != 200 || body != "me" {
		t.Error(code, body)
	}
	raw, _ := os.ReadFile(f.audit)
	if strings.Contains(string(raw), right) || strings.Contains(string(raw), "wrong") || strings.Contains(string(raw), "you") || strings.Count(string(raw), "login_failed") != 4 || !strings.Contains(string(raw), `"event":"login"`) {
		t.Errorf("%s", raw)
	}
	// OpenID Connect is not half there.
	if _, body := f.get(f.browser(), "/auth/login"); body != "page " {
		t.Error(body)
	}
	// Signing out.
	req, _ := http.NewRequest("POST", f.srv.URL+"/auth/logout", nil)
	req.Header.Set("Origin", f.srv.URL)
	if res, err := c.Do(req); err != nil || res.StatusCode != 204 {
		t.Fatal(res, err)
	}
	if code, _ := f.get(c, "/api/x"); code != 401 {
		t.Error("still in", code)
	}
}

func TestPasswordFromAnotherPage(t *testing.T) {
	f := passwordFixture(t)
	req, _ := http.NewRequest("POST", f.srv.URL+"/auth/password", strings.NewReader(`{"username":"me","password":"`+right+`"}`))
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Content-Type", "application/json")
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 403 || len(res.Cookies()) != 0 {
		t.Error(res.StatusCode)
	}
}

func TestNoPasswordWithOIDC(t *testing.T) {
	f := newFixture(t)
	if res, _ := f.signIn(f.browser(), "", "", ""); res.StatusCode != 404 {
		t.Error(res.StatusCode)
	}
}

func TestNewPasswordEndsSessions(t *testing.T) {
	f := passwordFixture(t)
	c := f.browser()
	f.signIn(c, "me", right, "")
	if code, _ := f.get(c, "/api/x"); code != 200 {
		t.Fatal(code)
	}
	old := f.cfg.LoginHash
	h, _ := bcrypt.GenerateFromPassword([]byte(right), bcrypt.MinCost) // the same password, set again
	f.cfg.LoginHash = string(h)
	if code, _ := f.get(c, "/api/x"); code != 401 {
		t.Error("the session outlives the password", code)
	}
	// After a restart its row is gone, so that not even the old password file brings it back.
	if _, err := New(f.cfg, f.st, f.s.audit, f.s.log); err != nil {
		t.Fatal(err)
	}
	f.cfg.LoginHash = old
	if code, _ := f.get(c, "/api/x"); code != 401 {
		t.Error("back again", code)
	}
}

// A session made with the password must not match "user:me" of a list for OpenID Connect, nor the other way round.
func TestChangeOfTheWayIn(t *testing.T) {
	f := passwordFixture(t)
	ctx := context.Background()
	local, _ := f.st.CreateSession(ctx, store.Identity{Subject: localSubject("me", f.cfg.LoginHash), Username: "me"})
	provider, _ := f.st.CreateSession(ctx, store.Identity{Subject: "u-1", Username: "me"})
	in := func(token string) bool {
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(&http.Cookie{Name: f.s.cookieName(), Value: token})
		_, err := f.s.identify(r)
		return err == nil
	}
	if !in(local) || in(provider) {
		t.Error("with the password")
	}
	f.cfg.LoginUser, f.cfg.LoginHash, f.cfg.Allowed = "", "", []string{"user:me"}
	if _, err := New(f.cfg, f.st, f.s.audit, f.s.log); err != nil {
		t.Fatal(err)
	}
	if in(local) || !in(provider) {
		t.Error("with OpenID Connect")
	}
}

func TestTooManyTries(t *testing.T) {
	f := passwordFixture(t)
	now := time.Now()
	var mu sync.Mutex
	f.s.tries.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	c := f.browser()
	// Many at once get no further than one after the other. What the browser claims about its address does not count, only what the proxy adds.
	var wg sync.WaitGroup
	codes := make(chan int, 40)
	for i := range 40 {
		wg.Go(func() {
			res, _ := f.signIn(c, "me", "wrong", fmt.Sprintf("10.9.9.%d, 192.0.2.7", i))
			codes <- res.StatusCode
		})
	}
	wg.Wait()
	close(codes)
	n := map[int]int{}
	for c := range codes {
		n[c]++
	}
	if n[403] != triesEach || n[429] != 40-triesEach {
		t.Error(n)
	}
	res, body := f.signIn(c, "me", right, "192.0.2.7")
	if res.StatusCode != 429 || res.Header.Get("Retry-After") == "" || !strings.Contains(body, "15 minutes") {
		t.Error("the right one, too late:", res.StatusCode, body)
	}
	if res, _ := f.signIn(c, "me", right, "192.0.2.8"); res.StatusCode != 204 {
		t.Error("another address is locked out too:", res.StatusCode)
	}
	mu.Lock()
	now = now.Add(tryWindow)
	mu.Unlock()
	if res, _ := f.signIn(c, "me", right, "192.0.2.7"); res.StatusCode != 204 {
		t.Error("locked for ever:", res.StatusCode)
	}
	// Somebody with many addresses.
	refused := 0
	for i := range triesAll + 10 {
		if res, _ := f.signIn(c, "me", "wrong", fmt.Sprintf("2001:db8:%x::1", i)); res.StatusCode == 429 {
			refused++
		}
	}
	if refused != 10 {
		t.Error("from many addresses:", refused)
	}
	if len(f.s.tries.from) > triesAll {
		t.Error("the list grows")
	}
}

func TestSource(t *testing.T) {
	for in, want := range map[string]string{"": "unknown", "x": "unknown", "192.0.2.1": "192.0.2.1", "10.0.0.1, 192.0.2.1": "192.0.2.1", "192.0.2.1:99": "192.0.2.1", "::ffff:192.0.2.1": "192.0.2.1",
		"2001:db8::1": "2001:db8::/64", "2001:db8::2": "2001:db8::/64", "[2001:db8:0:1::1]:9": "2001:db8:0:1::/64"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Forwarded-For", in)
		if got := source(r); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}

func TestHashPassword(t *testing.T) {
	for _, bad := range []string{"", "short", strings.Repeat("x", 73)} {
		if _, err := HashPassword(bad); err == nil {
			t.Error("accepted:", len(bad))
		}
	}
	h, err := HashPassword(right)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(h), []byte(right)) != nil {
		t.Error(h, err)
	}
	// bcrypt would ignore what comes after byte 72.
	f := passwordFixture(t)
	long := strings.Repeat("y", MaxPassword)
	b, _ := bcrypt.GenerateFromPassword([]byte(long), bcrypt.MinCost)
	f.cfg.LoginHash = string(b)
	if res, _ := f.signIn(f.browser(), "me", long+"z", ""); res.StatusCode != 403 {
		t.Error(res.StatusCode)
	}
	if res, _ := f.signIn(f.browser(), "me", long, ""); res.StatusCode != 204 {
		t.Error(res.StatusCode)
	}
}
