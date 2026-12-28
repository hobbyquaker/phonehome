package netbox

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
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
	cache := filepath.Join(t.TempDir(), "netbox.json")
	c, err := New(srv.URL, "t0ken", "", cache)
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
	again, _ := New(srv.URL, "t0ken", "", cache)
	if list, _, _ := again.Entries(); len(list) != 3 {
		t.Error("the answer does not survive a restart")
	}
	if other, _ := New("https://other.example.org", "t", "", cache); len(other.data.Entries) != 0 {
		t.Error("the answer of another server")
	}
}
