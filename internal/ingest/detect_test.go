package ingest

import (
	"context"
	"net/netip"
	"testing"

	"github.com/hobbyquaker/phonehome/internal/detect"
	"github.com/hobbyquaker/phonehome/internal/mdns"
	"github.com/hobbyquaker/phonehome/internal/netbox"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

func TestDetected(t *testing.T) {
	d, err := detect.New("", store.KnownKind)
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Detect: d, NetKinds: map[string]string{"media": "thing"}}
	b := setup(t, 0, opt)
	r := b.report()
	r.Devices = []wire.Device{{MAC: tvMAC, Net: "media", IP: "10.0.2.5", Name: "bedroom"}, {MAC: phoneMAC, Net: "media", IP: "10.0.2.6", Name: "max"},
		{MAC: pcMAC, Net: "media", IP: "10.0.2.7", Name: "Annas-iPhone"}}
	b.apply(r)
	is := func(mac, kind, by string) {
		t.Helper()
		if x := b.info[mac]; x.Kind != kind || x.KindBy != by || (x.Level == wire.Services) != (kind == "thing" || kind == "player") {
			t.Errorf("%s: %s by %q, level %s", mac, x.Kind, x.KindBy, x.Level)
		}
	}
	is(tvMAC, "thing", "network")
	is(phoneMAC, "unknown", "") // made-up address: the network must not make a phone a thing
	is(pcMAC, "phone", "name")

	ip := func(s string) netip.Addr { return netip.MustParseAddr(s) }
	seen := []mdns.Seen{{MAC: "02:00:5e:00:53:77", IP: ip("10.0.2.5"), Model: "AppleTV6,2"}, {IP: ip("10.0.2.7"), Model: "AppleTV6,2"}, {IP: ip("10.0.2.99"), Model: "AppleTV6,2"}}
	if err := b.SetSaid(context.Background(), seen); err != nil {
		t.Fatal(err)
	}
	is(tvMAC, "player", "model")
	is(pcMAC, "phone", "name") // whatever it says about itself
	if err := b.SetSaid(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	is(tvMAC, "player", "model") // silent, not gone

	b.open("", opt) // after a restart, before anybody has answered: otherwise the details would be folded
	is(tvMAC, "player", "model")
}

func TestKindFromNetBox(t *testing.T) {
	d, err := detect.New("", store.KnownKind)
	if err != nil {
		t.Fatal(err)
	}
	b := setup(t, 0, Options{Detect: d, RoleKinds: map[string]string{"switch": "network", "camera": "camera"}, NetKinds: map[string]string{"guests": "guest"}})
	for _, c := range []struct{ net, chosen, entry, role, kind, by string }{
		{"lan", "", "device", "Switch", "network", "netbox"},
		{"lan", "", "vm", "Container", "server", "netbox"},
		{"lan", "", "vm", "", "server", "netbox"},
		{"lan", "", "vm", "Camera", "camera", "netbox"},
		{"lan", "", "device", "Media", "player", "name"}, // a role without a kind: the name decides
		{"lan", "tv", "vm", "", "tv", ""},
		{"guests", "", "vm", "", "guest", "guest"},
	} {
		x := b.infoOf(&store.Device{MAC: tvMAC, Net: c.net, Lease: "appletv", Kind: c.chosen}, &netbox.Entry{Name: "x", Kind: c.entry, Role: c.role})
		if x.Kind != c.kind || x.KindBy != c.by {
			t.Errorf("%+v: %s by %q", c, x.Kind, x.KindBy)
		}
	}
}

func TestNamesFromDNS(t *testing.T) {
	b := setup(t, 0, Options{})
	r := b.report()
	r.Devices = []wire.Device{{MAC: tvMAC, Net: "media", IP: "10.0.2.5"}}
	b.apply(r)
	is := func(want string) {
		t.Helper()
		if x := b.info[tvMAC]; x.DNS != want {
			t.Errorf("%q instead of %q", x.DNS, want)
		}
	}
	b.SetNames(map[string]string{tvMAC: "tv.example.org"})
	is("tv.example.org")
	b.describe()
	is("tv.example.org")
	b.SetNames(nil) // no answer: it keeps its name
	is("tv.example.org")
	b.SetNames(map[string]string{tvMAC: ""})
	is("")
}

func TestSaid(t *testing.T) {
	b := setup(t, 0, Options{})
	r := b.report()
	r.Devices = []wire.Device{{MAC: tvMAC, Net: "media", IP: "10.0.2.5", Name: "chromecast"}}
	b.apply(r)
	ip := netip.MustParseAddr("10.0.2.5")
	cast, play := mdns.Seen{IP: ip, Model: "Long Name", Name: "Living Room", Rank: 2}, mdns.Seen{MAC: "02:00:5e:00:53:77", IP: ip, Model: "X1", Rank: 0}
	is := func(title, from, model string) {
		t.Helper()
		if x := b.info[tvMAC]; x.Title != title || x.From != from || x.Model != model {
			t.Errorf("%q from %s, %q", x.Title, x.From, x.Model)
		}
	}
	is("chromecast", "dhcp", "")
	for _, seen := range [][]mdns.Seen{{cast, play}, {play, cast}, {play}, nil} { // whatever the order, and what is not said again stays
		if err := b.SetSaid(context.Background(), seen); err != nil {
			t.Fatal(err)
		}
		is("Living Room", "mdns", "X1")
	}
	b.open("", Options{})
	is("Living Room", "mdns", "X1")
}
