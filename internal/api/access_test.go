package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hobbyquaker/phonehome/internal/store"
)

func (b *bench) make(name, scope string) string {
	b.t.Helper()
	var got struct{ Token string }
	if c := b.call("POST", "/api/read-tokens", map[string]string{"name": name, "scope": scope}, &got); c != http.StatusCreated || !strings.HasPrefix(got.Token, "ph_") || len(got.Token) != 46 {
		b.t.Fatal(c, got)
	}
	return got.Token
}

func (b *bench) access() (out []accessJSON) {
	b.t.Helper()
	var s struct{ Access *[]accessJSON }
	if c := b.call("GET", "/api/settings", nil, &s); c != http.StatusOK || s.Access == nil {
		b.t.Fatal(c, "no list")
	}
	return *s.Access
}

func TestAccessTokens(t *testing.T) {
	b := setup(t)
	b.call("POST", "/feed/v1", report(1), nil)
	now := time.Now()
	b.api.now = func() time.Time { return now }
	slot := (now.Unix()-90)/300 - 1
	for _, x := range b.in.Devices() {
		kind := map[string]string{"00:00:5e:00:53:01": "tv", "02:00:5e:00:53:02": "phone"}[x.MAC]
		if kind == "" {
			continue
		}
		if err := b.in.SetDevice(t.Context(), x.ID, "", kind); err != nil {
			t.Fatal(err)
		}
		if _, err := b.st.DB().Exec(`INSERT INTO sums5 (slot, device, dest, up, down, conns) VALUES (?, ?, 1, 10, 1000, 1)`, slot, x.ID); err != nil {
			t.Fatal(err)
		}
	}
	// listed devices belong to the key of the configuration only
	b.api.cfg.ReadDevices = map[string]string{"00:00:5e:00:53:01": "screen"}

	if len(b.access()) != 0 {
		t.Error("a list out of nothing")
	}
	sums, all := b.make(" Wall ", "dests"), b.make("Kitchen", "devices")
	c1, body1 := b.read("Bearer " + sums)
	c2, body2 := b.read("Bearer " + all)
	if c1 != 200 || c2 != 200 {
		t.Fatal(c1, body1, c2, body2)
	}
	for _, x := range []string{"busy", "screen", "00:5e", `"tv"`} {
		if strings.Contains(body1, x) {
			t.Errorf("%q for a key without devices: %s", x, body1)
		}
	}
	if !strings.Contains(body2, `"busy":[`) || !strings.Contains(body2, "02:00:5e:00:53:02") || !strings.Contains(body2, `"devices":[]`) {
		t.Error("devices missing or listed", body2)
	}

	// known: everything but the key
	list := b.access()
	if len(list) != 2 || list[0].Name != "Wall" || list[0].Scope != "dests" || list[1].Scope != "devices" || list[0].Fixed || list[0].Used == nil || list[0].Created == nil {
		t.Errorf("got %+v", list)
	}
	var raw struct{ Access any }
	b.call("GET", "/api/settings", nil, &raw)
	log, _ := os.ReadFile(filepath.Join(b.dir, "audit"))
	for _, f := range []string{"db", "db-wal"} {
		data, _ := os.ReadFile(filepath.Join(b.dir, f))
		if strings.Contains(string(data), sums) {
			t.Error("the token is in", f)
		}
	}
	if s := fmt.Sprint(raw.Access, string(log)); strings.Contains(s, "ph_") || !strings.Contains(string(log), `"name":"Wall"`) {
		t.Error(s)
	}

	// neither key opens anything else, wrong ones open nothing
	for _, h := range []string{"", "Bearer ", "Bearer ph_", "Bearer " + sums + "x", "Bearer " + sums[:45], sums, "Bearer " + strings.ToUpper(sums), "Bearer " + token, "Bearer ph_" + strings.Repeat("A", 43)} {
		if c, _ := b.read(h); c != http.StatusUnauthorized {
			t.Errorf("%q: %d", h, c)
		}
	}
	r, _ := http.NewRequest("POST", b.URL+"/feed/v1", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer "+all)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Error("a report with a key for dashboards", res.StatusCode)
	}

	// deleted: over at once, also for the last one
	if c := b.call("DELETE", fmt.Sprintf("/api/read-tokens/%d", list[0].ID), nil, nil); c != http.StatusNoContent {
		t.Fatal(c)
	}
	if c, _ := b.read("Bearer " + sums); c != http.StatusUnauthorized {
		t.Error("deleted, but", c)
	}
	if c, _ := b.read("Bearer " + all); c != http.StatusOK {
		t.Error("the other one:", c)
	}
	for path, want := range map[string]int{fmt.Sprint(list[0].ID): 404, "0": 404, "x": 404} {
		if c := b.call("DELETE", "/api/read-tokens/"+path, nil, nil); c != want {
			t.Error(path, c)
		}
	}
	b.call("DELETE", fmt.Sprintf("/api/read-tokens/%d", list[1].ID), nil, nil)
	if c, _ := b.read("Bearer " + all); c != http.StatusNotFound {
		t.Error("no key left:", c)
	}
	b.make("Third", "dests")
	if x := b.access(); len(x) != 1 || x[0].ID <= list[1].ID {
		t.Errorf("a number was used twice: %+v", x)
	}
}

func TestAccessLastUse(t *testing.T) {
	b := setup(t)
	b.call("POST", "/feed/v1", report(1), nil)
	now := time.Now().Truncate(time.Millisecond)
	b.api.now = func() time.Time { return now }
	token := "Bearer " + b.make("Wall", "dests")
	if x := b.access()[0]; x.Used != nil {
		t.Error("used before it was", x.Used)
	}
	b.read("Bearer ph_" + strings.Repeat("A", 43))
	if x := b.access()[0]; x.Used != nil {
		t.Error("a wrong key counts as use")
	}
	b.read(token)
	first := now
	now = now.Add(store.UsedEvery - time.Second)
	b.read(token)
	if x := b.access()[0]; x.Used == nil || !x.Used.Equal(first) {
		t.Error("written too often, or not at all", x.Used, first)
	}
	now = first.Add(store.UsedEvery)
	b.read(token)
	if x := b.access()[0]; !x.Used.Equal(now) {
		t.Error("not renewed", x.Used, now)
	}
	now = first.Add(-time.Hour) // the clock was wrong
	b.read(token)
	if x := b.access()[0]; !x.Used.Equal(now) {
		t.Error("stuck in the future", x.Used)
	}
	// a database that takes nothing more is no reason to refuse
	if _, err := b.st.DB().Exec(`CREATE TRIGGER no BEFORE UPDATE ON read_tokens BEGIN SELECT RAISE(ABORT, 'full'); END`); err != nil {
		t.Fatal(err)
	}
	now = first.Add(time.Minute)
	if c, body := b.read(token); c != http.StatusOK {
		t.Error(c, body)
	}
}

func TestAccessFromTheConfiguration(t *testing.T) {
	b := setup(t)
	b.call("POST", "/feed/v1", report(1), nil)
	b.api.cfg.ReadToken = readToken
	want := func(scope string) {
		t.Helper()
		if x := b.access(); len(x) != 1 || !x[0].Fixed || x[0].ID != 0 || x[0].Name != "PH_READ_TOKEN_FILE" || x[0].Scope != scope || x[0].Created != nil {
			t.Errorf("got %+v", x)
		}
	}
	want("dests")
	b.api.cfg.ReadDevices = map[string]string{"00:00:5e:00:53:01": "screen"}
	want("listed")
	b.api.cfg.ReadAll = true
	want("devices")
	if b.access()[0].Used != nil {
		t.Error("used")
	}
	other := b.make("Wall", "dests")
	for _, k := range []string{readToken, other} {
		if c, body := b.read("Bearer " + k); c != http.StatusOK {
			t.Error(c, body)
		}
	}
	if b.access()[0].Used == nil {
		t.Error("not used")
	}
}

func TestAccessRefuses(t *testing.T) {
	b := setup(t)
	b.lang = "en"
	b.make("Wall", "dests")
	for _, x := range []struct {
		name, scope string
		code        int
		text        string
	}{
		{"", "dests", 422, "enter a name"}, {"   ", "dests", 422, "enter a name"}, {strings.Repeat("ü", 61), "dests", 422, "60 characters"}, {"a\nb", "dests", 422, "60 characters"},
		{"wall", "dests", 422, "already a token"}, {"x", "listed", 400, ""}, {"x", "", 400, ""},
	} {
		var f failure
		if c := b.call("POST", "/api/read-tokens", map[string]string{"name": x.name, "scope": x.scope}, &f); c != x.code || !strings.Contains(f.Error.Message, x.text) {
			t.Errorf("%q %q: %d %+v", x.name, x.scope, c, f)
		}
	}
	for i := 1; i < store.MaxReadTokens; i++ {
		b.make(strings.Repeat("ü", 40)+fmt.Sprint(i), "devices")
	}
	var f failure
	if c := b.call("POST", "/api/read-tokens", map[string]string{"name": "one more", "scope": "dests"}, &f); c != http.StatusConflict || !strings.Contains(f.Error.Message, "20") {
		t.Error(c, f)
	}

	// another site, and somebody who only has a key
	for _, m := range [][2]string{{"POST", "/api/read-tokens"}, {"DELETE", "/api/read-tokens/1"}} {
		r, _ := http.NewRequest(m[0], b.URL+m[1], strings.NewReader(`{"name":"evil","scope":"devices"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Error("from another site:", m, res.StatusCode)
		}
	}
	if len(b.access()) != store.MaxReadTokens {
		t.Error("something changed")
	}
}

// Without the development mode: no session, no change, whatever key is shown.
func TestAccessNeedsASession(t *testing.T) {
	b := setup(t)
	key := b.make("Wall", "devices")
	b.api.cfg.Dev, b.api.cfg.BaseURL = false, b.URL
	b.api.cfg.LoginUser = "me"
	for _, m := range [][2]string{{"POST", "/api/read-tokens"}, {"DELETE", "/api/read-tokens/1"}, {"GET", "/api/settings"}, {"GET", "/api/devices"}} {
		r, _ := http.NewRequest(m[0], b.URL+m[1], strings.NewReader(`{"name":"evil","scope":"devices"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", b.URL)
		r.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Error(m, res.StatusCode)
		}
	}
	if c, _ := b.read("Bearer " + key); c != http.StatusServiceUnavailable {
		t.Error("the key itself:", c)
	}
	if list, err := b.st.ReadTokens(t.Context()); err != nil || len(list) != 1 {
		t.Error(list, err)
	}
}
