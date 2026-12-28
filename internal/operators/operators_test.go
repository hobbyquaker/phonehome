package operators

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const list = "198.18.0.0\t198.18.3.255\t64500\tDE\tONE-AS One Network GmbH\n198.18.4.0\t198.18.4.255\t0\tNone\tNot routed\n" +
	"198.18.5.0\t198.18.5.255\t64501\tUS\tTWO - Two, Inc.\n2001:2::\t2001:2:0:ffff:ffff:ffff:ffff:ffff\t64500\tFR\tONE-AS One Network GmbH\n"

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLookup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ops.tsv")
	write(t, path, list)
	d := Open(path)
	for a, want := range map[string]string{"198.18.3.9": "One Network GmbH DE", "198.18.4.1": "", "198.18.5.1": "Two, Inc. US", "198.18.6.1": "", "1.1.1.1": "",
		"2001:2:0:1::": "One Network GmbH FR", "2001:3::": "", "::ffff:198.18.5.1": "Two, Inc. US"} {
		e, ok := d.Lookup(netip.MustParseAddr(a))
		if got := strings.TrimSpace(e.Name + " " + e.Country); got != want || ok != (want != "") {
			t.Errorf("%s: %q", a, got)
		}
	}
	// A broken list does not replace a good one.
	write(t, path, "<html>\n")
	os.Chtimes(path, time.Now(), time.Now().Add(time.Hour)) //nolint:errcheck
	if d.Reload() == nil {
		t.Error("garbage accepted")
	}
	if _, ok := d.Lookup(netip.MustParseAddr("198.18.5.1")); !ok {
		t.Error("the old list is gone")
	}
	var none *DB
	if _, ok := none.Lookup(netip.MustParseAddr("198.18.5.1")); ok {
		t.Error("nil knows something")
	}
	if _, _, err := Open("/nonexistent").Status(); err == nil {
		t.Error("a missing file is not mentioned")
	}
}

func TestUpdate(t *testing.T) {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write([]byte(list)) //nolint:errcheck
	w.Close()
	body, status := z.Bytes(), 200
	var asked *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r
		w.WriteHeader(status)
		w.Write(body) //nolint:errcheck
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "ops.gz")
	if n, err := Update(context.Background(), srv.URL+"/list", path, 3); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if asked.URL.RawQuery != "" || asked.ContentLength > 0 || asked.Header.Get("User-Agent") != "phonehome" {
		t.Errorf("%+v", asked)
	}
	before, _ := os.ReadFile(path)
	fail := func(what string, least int) {
		t.Helper()
		if _, err := Update(context.Background(), srv.URL, path, least); err == nil {
			t.Error(what, "accepted")
		}
		if now, _ := os.ReadFile(path); !bytes.Equal(now, before) {
			t.Error(what, "replaced the list")
		}
	}
	fail("a list that has shrunk", 100)
	status = 500
	fail("an error", 1)
	status, body = 200, z.Bytes()[:40]
	fail("half a file", 1)
	body = []byte("<html>")
	fail("a web page", 1)
	if left, _ := filepath.Glob(filepath.Dir(path) + "/.operators*"); len(left) > 0 {
		t.Error(left)
	}
}

// TestRealList runs with the real file: OPERATORS=<path> go test. It is not part of the repository.
func TestRealList(t *testing.T) {
	path := os.Getenv("OPERATORS")
	if path == "" {
		t.Skip("OPERATORS")
	}
	at := time.Now()
	d := Open(path)
	n, _, err := d.Status()
	t.Log(n, "networks in", time.Since(at), err)
	for _, a := range []string{"8.8.8.8", "1.1.1.1", "9.9.9.9", "2620:fe::fe", "2001:4860:4860::8888", "192.0.2.1"} {
		e, ok := d.Lookup(netip.MustParseAddr(a))
		t.Log(a, e, ok)
	}
}
