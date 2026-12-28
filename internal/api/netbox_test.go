package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hobbyquaker/phonehome/internal/wire"
)

const nbToken = "0123456789abcdef0123456789abcdef01234567"

// fakeNetbox has one device, the television of report(), with the role "Screen".
func fakeNetbox(t *testing.T) (*httptest.Server, *int) {
	status := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token "+nbToken || *status != 0 {
			w.WriteHeader(max(403, *status))
			fmt.Fprint(w, `{"detail":"Invalid token"}`)
			return
		}
		switch r.URL.Path {
		case "/api/dcim/devices/":
			fmt.Fprint(w, `{"count":1,"results":[{"id":7,"name":"Screen upstairs","role":{"name":"Screen"}}]}`)
		case "/api/dcim/interfaces/":
			fmt.Fprint(w, `{"count":1,"results":[{"device":{"id":7},"mac_address":"00:00:5E:00:53:01"}]}`)
		default:
			fmt.Fprint(w, `{"count":0,"results":[]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, status
}

type failure struct {
	Error struct {
		Code, Message, Detail string
		Fields                map[string]string
	}
}

func TestNetboxOnThePage(t *testing.T) {
	b := setup(t)
	b.lang = "en"
	nb, status := fakeNetbox(t)
	b.call("POST", "/feed/v1", report(1, wire.Row{Dev: 0, Up: 1, Down: 1, Conns: 1}), nil)
	type settings struct {
		Netbox netboxJSON `json:"netbox"`
	}
	var s settings
	device := func() deviceJSON {
		var list struct{ Devices []deviceJSON }
		b.call("GET", "/api/devices", nil, &list)
		for _, d := range list.Devices {
			if d.MAC == "00:00:5e:00:53:01" {
				return d
			}
		}
		t.Fatal("gone")
		return deviceJSON{}
	}

	var f failure
	if c := b.call("POST", "/api/netbox/test", map[string]string{"url": nb.URL, "token": strings.Repeat("9", 40)}, &f); c != 502 || f.Error.Message != "NetBox refuses the token." {
		t.Error(c, f)
	}
	if c := b.call("PUT", "/api/netbox", map[string]string{"url": nb.URL, "token": strings.Repeat("9", 40)}, nil); c != 502 {
		t.Error("a connection that does not work was stored", c)
	}
	var found map[string]int
	if c := b.call("POST", "/api/netbox/test", map[string]string{"url": nb.URL, "token": nbToken}, &found); c != 200 || found["devices"] != 1 || found["vms"] != 0 {
		t.Error(c, found)
	}
	if b.call("GET", "/api/settings", nil, &s); s.Netbox.On || s.Netbox.HasToken {
		t.Error("a test has stored something")
	}
	if c := b.call("PUT", "/api/netbox", map[string]string{"url": nb.URL + "/", "token": nbToken}, nil); c != 204 {
		t.Fatal(c)
	}
	if d := device(); d.Name != "Screen upstairs" || d.Kind != "unknown" {
		t.Errorf("%+v", d)
	}
	if b.call("GET", "/api/settings", nil, &s); !s.Netbox.On || !s.Netbox.HasToken || len(s.Netbox.Roles) != 1 || s.Netbox.Roles[0] != (roleJSON{"Screen", "", 1}) {
		t.Errorf("%+v", s)
	}
	if c := b.call("PUT", "/api/netbox/roles", map[string]any{"roles": map[string]string{"Screen": "fridge"}}, nil); c != 422 {
		t.Error(c)
	}
	if c := b.call("PUT", "/api/netbox/roles", map[string]any{"roles": map[string]string{"Screen": "tv"}}, nil); c != 204 {
		t.Error(c)
	}
	if d := device(); d.Kind != "tv" || d.Level != "services" {
		t.Errorf("%+v", d)
	}
	b.call("POST", "/feed/v1", report(2, wire.Row{Dev: 0, Net: "198.18.3.0/24", Class: "web", Hosts: []string{"a.netflix.com"}, Up: 10, Down: 1000, Conns: 1}), nil)
	hosts := func() (n int) {
		b.st.DB().QueryRow(`SELECT count(*) FROM hosts`).Scan(&n) //nolint:errcheck
		return n
	}
	if hosts() != 1 {
		t.Fatal("no details to lose")
	}

	// Another address needs the token again, and the stored one goes nowhere.
	f = failure{}
	if c := b.call("PUT", "/api/netbox", map[string]string{"url": "https://evil.example.org"}, &f); c != 422 || f.Error.Fields["token"] == "" {
		t.Error(c, f)
	}

	// Everything that would delete details asks first.
	for _, x := range []struct {
		method, path string
		body         map[string]any
	}{
		{"POST", "/api/netbox/off", map[string]any{}},
		{"PUT", "/api/netbox/roles", map[string]any{"roles": map[string]string{"screen": ""}}},
		{"PUT", "/api/netbox/roles", map[string]any{"roles": map[string]string{"screen": "phone"}}},
	} {
		f = failure{}
		if c := b.call(x.method, x.path, x.body, &f); c != 409 || f.Error.Code != "loses" || !strings.Contains(f.Error.Message, "affected: 1.") {
			t.Error(x.path, c, f)
		}
		if hosts() != 1 || device().Kind != "tv" {
			t.Fatal("it happened without a yes: ", x.path)
		}
	}

	// NetBox away: the old answer and the kinds stay.
	*status = 500
	b.api.netbox.Refresh(t.Context()) //nolint:errcheck
	if b.call("GET", "/api/settings", nil, &s); s.Netbox.Error != "NetBox answers with 500 Internal Server Error" || s.Netbox.Entries != 1 || device().Kind != "tv" {
		t.Errorf("%+v", s.Netbox)
	}

	if c := b.call("POST", "/api/netbox/off", map[string]any{"confirm": true, "forget": true}, nil); c != 204 || hosts() != 0 || device().Kind != "unknown" {
		t.Error("off", c, hosts())
	}

	for _, file := range []string{"audit", "netbox.json"} {
		if raw, _ := os.ReadFile(filepath.Join(b.dir, file)); strings.Contains(string(raw), nbToken) {
			t.Error("the token is in", file)
		}
	}
	var n int
	if b.st.DB().QueryRow(`SELECT count(*) FROM settings WHERE instr(value, ?)`, nbToken).Scan(&n); n != 0 { //nolint:errcheck
		t.Error("the token is still in the database")
	}
}

func TestLanguage(t *testing.T) {
	b := setup(t)
	b.call("POST", "/feed/v1", report(1), nil)
	var f failure
	for l, want := range map[string]string{"de": "Diesen Zeitraum gibt es nicht.", "en": "There is no such range of time.", "fr": "There is no such range of time."} {
		b.lang = l
		if b.call("GET", "/api/devices?range=9y", nil, &f); f.Error.Message != want {
			t.Error(l, f.Error.Message)
		}
	}
	if c := b.call("PUT", "/api/settings", map[string]string{"language": "fr"}, nil); c != 422 {
		t.Error(c)
	}
	if c := b.call("PUT", "/api/settings", map[string]string{"language": "en"}, nil); c != 204 || b.api.msgs.Lang() != "en" {
		t.Error(c)
	}
	var s struct{ Language string }
	if b.call("GET", "/api/settings", nil, &s); s.Language != "en" {
		t.Error(s)
	}
}
