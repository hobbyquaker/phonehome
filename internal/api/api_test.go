package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hobbyquaker/phonehome/internal/audit"
	"github.com/hobbyquaker/phonehome/internal/auth"
	"github.com/hobbyquaker/phonehome/internal/config"
	"github.com/hobbyquaker/phonehome/internal/db"
	"github.com/hobbyquaker/phonehome/internal/ingest"
	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/netbox"
	"github.com/hobbyquaker/phonehome/internal/notify"
	"github.com/hobbyquaker/phonehome/internal/operators"
	"github.com/hobbyquaker/phonehome/internal/rules"
	"github.com/hobbyquaker/phonehome/internal/sim"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

const token = "a-token-that-is-only-for-the-tests-0123456789"

type bench struct {
	*httptest.Server
	t   *testing.T
	api *API
	in  *ingest.Service
	st  *store.Store
	dir string

	lang string
}

func setup(t *testing.T) *bench {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{Version: "test", Dev: true, BaseURL: "http://127.0.0.1", FeedToken: token, HostDays: 30, MaxBytes: 50 << 20, Zone: time.UTC, OperatorsFile: filepath.Join(dir, "ops")}
	if err := os.WriteFile(cfg.OperatorsFile, []byte(sim.Operators), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), filepath.Join(dir, "db"), cfg.MaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := store.New(d)
	st.Configure(time.UTC, cfg.MaxBytes)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	al, err := audit.Open(filepath.Join(dir, "audit"))
	if err != nil {
		t.Fatal(err)
	}
	au, err := auth.New(cfg, st, al, log)
	if err != nil {
		t.Fatal(err)
	}
	rs, _ := rules.Load("")
	ops := operators.Open(cfg.OperatorsFile)
	msgs := notify.New(st, log, func() {})
	if err := msgs.SetLang(context.Background(), lang.DE); err != nil {
		t.Fatal(err)
	}
	nb, err := netbox.Open(context.Background(), st, netbox.Env{}, filepath.Join(dir, "netbox.json"), log)
	if err != nil {
		t.Fatal(err)
	}
	in, err := ingest.New(context.Background(), st, rs, ops, nb, msgs, log, ingest.Options{Keep: store.DefaultKeep, LearningDays: 28, NetKinds: map[string]string{"guests": "guest"}, Zone: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t, in: in, st: st, dir: dir, lang: "de", api: New(cfg, st, in, au, al, nb, ops, msgs, NewHub(), log, nil)}
	b.Server = httptest.NewServer(b.api.Handler())
	t.Cleanup(b.Close)
	return b
}

func (b *bench) call(method, path string, body any, out any) int {
	b.t.Helper()
	var raw []byte
	switch x := body.(type) {
	case nil:
	case string:
		raw = []byte(x)
	default:
		raw, _ = json.Marshal(x)
	}
	r, err := http.NewRequest(method, b.URL+path, bytes.NewReader(raw))
	if err != nil {
		b.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept-Language", b.lang)
	if path == "/feed/v1" {
		r.Header.Set("Authorization", "Bearer "+token)
	} else {
		r.Header.Set("Origin", b.URL)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	if out != nil {
		if err := json.Unmarshal(got, out); err != nil {
			b.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, got)
		}
	}
	return res.StatusCode
}

func report(seq uint64, rows ...wire.Row) *wire.Report {
	now := time.Now().Unix()
	return &wire.Report{V: 1, Run: strings.Repeat("ab", 8), Seq: seq, From: now - 60, To: now, Status: wire.Status{Acct: true},
		Devices: []wire.Device{{MAC: "00:00:5e:00:53:01", Net: "media", Name: "tv"}, {MAC: "02:00:5e:00:53:02", Net: "lan", Name: "phone"}, {MAC: "00:00:5e:00:53:03", Net: "guests", Name: "visitor"}}, Rows: rows}
}

func TestFeedRefuses(t *testing.T) {
	b := setup(t)
	for _, h := range []string{"", "Bearer ", "Bearer wrong", token, "Basic " + token} {
		r, _ := http.NewRequest("POST", b.URL+"/feed/v1", strings.NewReader("{}"))
		if h != "" {
			r.Header.Set("Authorization", h)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Errorf("%q: %d", h, res.StatusCode)
		}
	}
	for name, c := range map[string]struct {
		body any
		want int
	}{
		"garbage":     {"\x00\xff{", 400},
		"other json":  {`[1,2]`, 400},
		"version":     {`{"v":9}`, 422},
		"no device":   {report(1, wire.Row{Dev: 7}), 422},
		"net address": {report(1, wire.Row{Dev: 0, Net: "198.18.3.77/32", Class: "web"}), 422},
		"html name":   {report(1, wire.Row{Dev: 0, Net: "198.18.3.0/24", Class: "web", Hosts: []string{"<b>x"}}), 422},
		"too large":   {`"` + strings.Repeat("x", wire.MaxBody+10) + `"`, 413},
	} {
		if got := b.call("POST", "/feed/v1", c.body, nil); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
	var n int
	if b.st.DB().QueryRow(`SELECT count(*) FROM devices`).Scan(&n); n != 0 { //nolint:errcheck
		t.Error("something of it was stored")
	}
}

func TestHealth(t *testing.T) {
	b := setup(t)
	word := func() string {
		var h map[string]string
		b.call("GET", "/healthz", nil, &h)
		return h["feeder"]
	}
	if w := word(); w != "never" {
		t.Error(w)
	}
	r := report(1)
	r.Status.Acct = false
	b.call("POST", "/feed/v1", r, nil)
	if w := word(); w != "not_counting" {
		t.Error(w)
	}
	b.call("POST", "/feed/v1", report(2), nil)
	if w := word(); w != "ok" {
		t.Error(w)
	}
	b.api.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	if w := word(); w != "late" {
		t.Error(w)
	}
}

func TestPage(t *testing.T) {
	b := setup(t)
	rows := []wire.Row{{Dev: 0, Net: "198.18.3.0/24", Class: "web", Hosts: []string{"a.netflix.com"}, Up: 10, Down: 1000, Conns: 1}, {Dev: 1, Up: 7, Down: 8, Conns: 1}, {Dev: 2, Up: 7, Down: 8, Conns: 1}}
	if c := b.call("POST", "/feed/v1", report(1, rows...), nil); c != 200 {
		t.Fatal(c)
	}
	type devices struct{ Devices []deviceJSON }
	var list devices
	b.call("GET", "/api/devices", nil, &list)
	if len(list.Devices) != 2 {
		t.Fatalf("a guest is listed: %+v", list)
	}
	tv := list.Devices[0]
	if tv.Name != "tv" {
		tv = list.Devices[1]
	}
	path := fmt.Sprintf("/api/devices/%d", tv.ID)
	if c := b.call("PUT", path, map[string]string{"name": "Fernseher", "kind": "fridge"}, nil); c != 422 {
		t.Error("kind:", c)
	}
	if c := b.call("PUT", path, map[string]string{"name": "Fernseher", "kind": "tv"}, nil); c != 204 {
		t.Error(c)
	}
	var reply wire.Reply
	b.call("POST", "/feed/v1", report(2, rows...), &reply)
	if reply.Levels["00:00:5e:00:53:01"] != "services" || reply.Levels["02:00:5e:00:53:02"] != "" || reply.Levels["00:00:5e:00:53:03"] != "off" {
		t.Error(reply)
	}
	for _, rng := range []string{"24h", "7d", "30d", "1y"} {
		var o struct {
			Devices []deviceJSON
			Flows   []flowJSON
			Dests   map[string]destJSON
			Totals  map[string][2]int64
		}
		if c := b.call("GET", "/api/overview?range="+rng, nil, &o); c != 200 || len(o.Devices) != 1 || len(o.Flows) != 2 || o.Totals["unknown"][0] != 14 {
			t.Errorf("%s: %d %+v", rng, c, o)
		}
		// Hidden kinds are gone from every table, but still named, so that they can be brought back.
		for hide, want := range map[string][3]int{"unknown": {1, 2, 0}, "tv": {0, 0, 1}, "tv,unknown": {0, 0, 0}} {
			var h struct {
				Devices []deviceJSON
				Flows   []flowJSON
				Dests   map[string]destJSON
				Totals  map[string][2]int64
				Kinds   map[string]int
			}
			c := b.call("GET", "/api/overview?hide="+hide+"&range="+rng, nil, &h)
			if got := [3]int{len(h.Devices), len(h.Flows), len(h.Totals)}; c != 200 || got != want || h.Kinds["tv"] != 1 || h.Kinds["unknown"] != 1 || len(h.Flows) == 0 && len(h.Dests) != 0 {
				t.Errorf("%s without %s: %d %+v", rng, hide, c, h)
			}
		}
		var one struct {
			Device deviceJSON
			Dests  []contactJSON
			Series []seriesJSON
		}
		if c := b.call("GET", path+"?range="+rng, nil, &one); c != 200 || one.Device.Up != 20 || len(one.Dests) != 2 {
			t.Errorf("%s: %d %+v", rng, c, one)
		}
		for _, d := range one.Dests {
			if d.Name != "Netflix" {
				continue
			}
			var h struct {
				Hosts []struct {
					Names []string
					Up    int64
				}
			}
			if c := b.call("GET", fmt.Sprintf("/api/hosts?dest=%d&device=%d&range=%s", d.ID, tv.ID, rng), nil, &h); c != 200 || len(h.Hosts) != 1 || h.Hosts[0].Names[0] != "a.netflix.com" {
				t.Errorf("%d %+v", c, h)
			}
			if c := b.call("GET", fmt.Sprintf("/api/dests/%d?range=%s", d.ID, rng), nil, nil); c != 200 {
				t.Error(c)
			}
		}
	}
	for path, want := range map[string]int{"/api/overview?range=5y": 400, "/api/overview?hide=fridge": 400, "/api/overview?hide=phone,": 200, "/api/devices/99": 404, "/api/devices/x": 404, "/api/dests/1": 404, "/api/hosts": 400, "/api/nothing": 404, "/api/state": 200, "/api/events": 200, "/api/settings": 200} {
		if c := b.call("GET", path, nil, nil); c != want {
			t.Errorf("%s: %d, want %d", path, c, want)
		}
	}
	if c := b.call("PUT", "/api/settings", map[string]any{"levels": map[string]string{"tv": "everything"}}, nil); c != 422 {
		t.Error(c)
	}
	if c := b.call("PUT", "/api/settings", map[string]any{"levels": map[string]string{"tv": "totals"}}, nil); c != 204 {
		t.Error(c)
	}
	var n int
	if b.st.DB().QueryRow(`SELECT count(*) FROM hosts`).Scan(&n); n != 0 { //nolint:errcheck
		t.Error("host names are left after the level went down")
	}
	if c := b.call("DELETE", path, nil, nil); c != 204 || b.call("GET", path, nil, nil) != 404 {
		t.Error(c)
	}
}

func TestForeignSite(t *testing.T) {
	b := setup(t)
	r, _ := http.NewRequest("POST", b.URL+"/api/learning/end", nil)
	r.Header.Set("Origin", "https://evil.example")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Error(res.StatusCode)
	}
}
