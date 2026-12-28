package mdns

import (
	"net/netip"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func answer(t *testing.T, name, host string, txt []string, ip *[4]byte) []byte {
	t.Helper()
	h := func(n string, ty dnsmessage.Type) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(n), Type: ty, Class: dnsmessage.ClassINET, TTL: 120}
	}
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Answers: []dnsmessage.Resource{{Header: h(name, dnsmessage.TypeTXT), Body: &dnsmessage.TXTResource{TXT: txt}}},
		Additionals: []dnsmessage.Resource{{Header: h(name, dnsmessage.TypeSRV), Body: &dnsmessage.SRVResource{Port: 7000, Target: dnsmessage.MustNewName(host)}}}}
	if ip != nil {
		m.Additionals = append(m.Additionals, dnsmessage.Resource{Header: h(host, dnsmessage.TypeA), Body: &dnsmessage.AResource{A: *ip}})
	}
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParse(t *testing.T) {
	router, box := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.9")
	four := box.As4()
	b := answer(t, "Bedroom._airplay._tcp.local.", "Bedroom.local.", []string{"deviceid=02:00:5E:00:53:09", "model=AppleTV6,2"}, &four)
	got := parse(b, router)
	if len(got) != 1 || got[0].Model != "AppleTV6,2" || got[0].Name != "Bedroom" || got[0].MAC != "02:00:5e:00:53:09" || got[0].IP != box {
		t.Errorf("passed on by the router: %+v", got)
	}
	for _, c := range []struct {
		service string
		txt     []string
		want    Seen
	}{
		{"X-123._googlecast._tcp.local.", []string{"md=Cast\x00 Name", "fn=Living Room"}, Seen{Model: "Cast Name", Name: "Living Room", Rank: 2}},
		{"00005E005309@Küche._raop._tcp.local.", []string{"am=Exact"}, Seen{Model: "Exact", Name: "Küche", Rank: 1}},
		{"Annas iPad._companion-link._tcp.local.", []string{"rpVr=1"}, Seen{Name: "Annas iPad", Rank: 3}},
		{"Oven A1._HomeConnect._tcp.local.", []string{"brand=ACME", "vib=A1", "mac=00005E005309"}, Seen{MAC: "00:00:5e:00:53:09", Model: "ACME A1", Name: "Oven A1", Kind: "appliance", Rank: 4}},
		{"relay-2._esphomelib._tcp.local.", []string{"platform=ESP32", "board=x", "friendly_name=Lights"}, Seen{Model: "ESP32 x", Name: "Lights", Kind: "thing", Rank: 5}},
		{"relay-3._esphomelib._tcp.local.", nil, Seen{Name: "relay-3", Kind: "thing", Rank: 5}},
	} {
		c.want.IP = box
		if got := parse(answer(t, c.service, "x.local.", append(c.txt, "a=b"), nil), box); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: %+v", c.service, got)
		}
	}
	for _, s := range []string{"X._ipp._tcp.local.", "X._device-info._tcp.local.", "X._hap._tcp.local.", "_airplay._tcp.local."} {
		if got := parse(answer(t, s, "x.local.", []string{"model=MacPro7,1", "ty=Printer"}, nil), box); got != nil {
			t.Error("says nothing certain about the machine:", got)
		}
	}
	for i := range b {
		parse(b[:i], box) // cut off: no panic
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0})
	f.Fuzz(func(_ *testing.T, b []byte) { parse(b, netip.MustParseAddr("192.0.2.1")) })
}
