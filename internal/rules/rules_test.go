package rules

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/operators"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// TestEnglish: a name that is a word and not a brand has an English form.
func TestEnglish(t *testing.T) {
	s, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	word := regexp.MustCompile(`[äöüß]|-Cloud| und |Uhrzeit|daten\b|berichte\b`)
	for _, r := range s.Rules {
		if word.MatchString(r.Name) && lang.EN.Dest(r.Name) == r.Name {
			t.Error("no English for", r.Name)
		}
	}
	db := operators.Open("/nonexistent")
	for _, d := range []Dest{s.Resolve(db, wire.Many, "", nil), s.Resolve(db, "198.18.0.0/24", "web", nil), s.Resolve(db, "198.18.0.0/24", wire.NTP, nil), s.Resolve(db, "198.18.0.0/24", wire.DNS, nil)} {
		if lang.EN.Dest(d.Name) == d.Name {
			t.Error("no English for", d.Name)
		}
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	ops := filepath.Join(dir, "ops")
	os.WriteFile(ops, []byte("198.18.0.0\t198.18.0.255\t16509\tUS\tAMAZON-02 - Amazon\n198.18.1.0\t198.18.1.255\t2906\tUS\tNF\n198.18.2.0\t198.18.2.255\t64500\tDE\tX-AS Klein GmbH\n"), 0o600) //nolint:errcheck
	own := filepath.Join(dir, "own.yml")
	os.WriteFile(own, []byte("- {key: cam, name: Kamera-Hersteller, kind: service, names: [cam.vendor.example]}\n- {key: lg, name: LG Electronics, kind: service, names: [special.amazon.com]}\n"), 0o600) //nolint:errcheck
	s, err := Load(own)
	if err != nil {
		t.Fatal(err)
	}
	db := operators.Open(ops)
	for _, c := range []struct{ net, class, hosts, want string }{
		{"198.18.0.0/24", "web", "", "operator aws operator"},
		{"198.18.0.0/24", "web", "www.netflix.com", "service netflix name"},
		{"198.18.0.0/24", "web", "notnetflix.com", "operator aws operator"},
		{"198.18.0.0/24", "web", "netflix.com.evil.example", "operator aws operator"},
		{"198.18.0.0/24", "web", "x.cam.vendor.example", "service cam name"},
		{"198.18.0.0/24", "web", "a.special.amazon.com", "service lg name"},
		{"198.18.0.0/24", "web", "avs-alexa-eu.amazon.com", "service alexa name"},
		{"198.18.0.0/24", "web", "www.amazon.com", "service amazon name"},
		{"198.18.0.0/24", "web", "a.netflix.com b.nflxvideo.net", "service netflix name"},
		{"198.18.0.0/24", "web", "a.netflix.com b.spotify.com", "operator aws ambiguous"},
		{"198.18.0.0/24", "web", "a.netflix.com unknown.example", "operator aws ambiguous"},
		{"198.18.0.0/24", "web", "unknown.example other.example", "operator aws operator"},
		{"198.18.1.0/24", "quic", "", "service netflix asn"},
		{"198.18.2.0/24", "ntp", "", "service ntp port"},
		{"198.18.2.0/24", "other", "", "operator as-64500 operator"},
		{"198.18.2.0/24", "dot", "", "service dns port"},
		{"198.18.9.0/24", "web", "", "unknown unknown "},
		{"198.18.9.0/24", "web", "www.lge.com", "service lg name"},
		{"8.8.8.0/24", "web", "", "service dns-google net"},
		{"2606:4700:4700::/48", "quic", "", "service dns-cloudflare net"},
		{"*", "other", "", "unknown many "},
	} {
		d := s.Resolve(db, c.net, c.class, strings.Fields(c.hosts))
		if got := d.Kind + " " + d.Key + " " + d.By; got != c.want {
			t.Errorf("%s %s %s: %s, want %s", c.net, c.class, c.hosts, got, c.want)
		}
		if d.Name == "" {
			t.Errorf("%+v has no name", d)
		}
	}
	if d := s.Resolve(db, "198.18.0.0/24", "web", []string{"www.lge.com"}); d.Name != "LG Electronics" || d.Operator != "Amazon-Cloud" || d.Country != "US" {
		t.Errorf("%+v", d)
	}
	if !s.Resolve(db, "8.8.8.0/24", "web", nil).Resolver {
		t.Error("DNS over HTTPS is not seen")
	}
	if d := s.Resolve(nil, "198.18.1.0/24", "web", nil); d.Kind != Unknown {
		t.Errorf("without a list nothing is known: %+v", d)
	}
}

func TestBrokenFiles(t *testing.T) {
	for _, bad := range []string{"x: y", "- {key: A B, name: x, kind: service}", "- {key: a, name: x, kind: thing}", "- {key: a, name: x, kind: service, nets: [1.2.3.4/32]}",
		"- {key: a, name: x, kind: service, names: [nodot]}", "- {key: a, name: x, kind: service, unknown: 1}"} {
		p := filepath.Join(t.TempDir(), "x.yml")
		os.WriteFile(p, []byte(bad), 0o600) //nolint:errcheck
		if _, err := Load(p); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestEveryRuleHasASource(t *testing.T) {
	s, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range s.Rules {
		for _, w := range strings.Fields(r.Source) {
			if !strings.Contains("dlc asn docs own", w) {
				t.Errorf("%s: %q", r.Key, w)
			}
		}
		if r.Source == "" || len(r.Names)+len(r.Nets)+len(r.ASN) == 0 {
			t.Errorf("%s: no source or no hint", r.Key)
		}
	}
}
