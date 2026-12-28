package dnsread

import (
	"encoding/binary"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/hobbyquaker/phonehome/internal/wire"
)

func message(t testing.TB, change func(*dnsmessage.Message)) []byte {
	n := dnsmessage.MustNewName("Api.Vendor.Example.")
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Questions: []dnsmessage.Question{{Name: n, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
		Answers: []dnsmessage.Resource{
			{Header: dnsmessage.ResourceHeader{Name: n, Class: dnsmessage.ClassINET, TTL: 300}, Body: &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName("x.cdn.example.")}},
			{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("x.cdn.example."), Class: dnsmessage.ClassINET, TTL: 60}, Body: &dnsmessage.AResource{A: [4]byte{198, 18, 0, 1}}},
			{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("x.cdn.example."), Class: dnsmessage.ClassINET, TTL: 90}, Body: &dnsmessage.AResource{A: [4]byte{198, 18, 0, 2}}},
		}}
	if change != nil {
		change(&m)
	}
	b, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParse(t *testing.T) {
	var a Answer
	whole := message(t, nil)
	if err := Parse(whole, &a); err != nil || a.Name != "api.vendor.example" || len(a.Addrs) != 2 || a.TTL.Seconds() != 60 {
		t.Fatalf("%v %+v", err, a)
	}
	// Cut off anywhere: never more than what is complete, and no crash.
	for i := range whole {
		if err := Parse(whole[:i], &a); err == nil && (len(a.Addrs) == 0 || len(a.Addrs) > 1) {
			t.Errorf("cut at %d: %+v", i, a)
		}
	}
	if err := Parse(whole[:len(whole)-3], &a); err != nil || len(a.Addrs) != 1 {
		t.Errorf("the first address is complete: %v %+v", err, a)
	}
	for name, change := range map[string]func(*dnsmessage.Message){
		"a question":      func(m *dnsmessage.Message) { m.Response = false },
		"an error":        func(m *dnsmessage.Message) { m.RCode = dnsmessage.RCodeNameError },
		"no address":      func(m *dnsmessage.Message) { m.Answers = m.Answers[:1] },
		"another type":    func(m *dnsmessage.Message) { m.Questions[0].Type = dnsmessage.TypeTXT },
		"no question":     func(m *dnsmessage.Message) { m.Questions = nil },
		"no dot":          func(m *dnsmessage.Message) { m.Questions[0].Name = dnsmessage.MustNewName("printer.") },
		"not a host name": func(m *dnsmessage.Message) { m.Questions[0].Name = dnsmessage.MustNewName("<script>.example.") },
	} {
		if Parse(message(t, change), &a) == nil {
			t.Errorf("%s was accepted: %+v", name, a)
		}
	}
	// A name that points at itself, and two that point at each other.
	head := []byte{0, 1, 0x80, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, loop := range [][]byte{{0xc0, 12, 0, 1, 0, 1}, {0xc0, 14, 0xc0, 12, 0, 1, 0, 1}, {1, 'a', 0xc0, 12, 0, 1, 0, 1}} {
		if Parse(append(append([]byte{}, head...), loop...), &a) == nil {
			t.Error("a loop was accepted")
		}
	}
}

func packet6(proto byte, l4 []byte) []byte {
	p := make([]byte, 40, 40+len(l4))
	p[0], p[6] = 0x60, proto
	p[39] = 9
	return append(p, l4...)
}

func TestSplit(t *testing.T) {
	msg := message(t, nil)
	udp := append([]byte{0, 53, 1, 1, 0, 0, 0, 0}, msg...)
	tcp := append(make([]byte, 20), byte(len(msg)>>8), byte(len(msg)))
	tcp[1], tcp[12] = 53, 5<<4
	tcp = append(tcp, msg...)
	for _, x := range []struct {
		proto byte
		l4    []byte
	}{{17, udp}, {6, tcp}} {
		c, m, err := Split(packet6(x.proto, x.l4))
		if err != nil || c.String() != "::9" || string(m) != string(msg) {
			t.Errorf("%d: %v %v", x.proto, c, err)
		}
	}
	if _, _, err := Split(packet6(6, tcp[:len(tcp)-1])); err == nil {
		t.Error("half an answer over TCP")
	}
	v4 := append([]byte{0x45, 0, 0, 0, 0, 0, 0x20, 0, 64, 17, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2}, udp...)
	if _, _, err := Split(v4); err == nil {
		t.Error("a fragment")
	}
	binary.BigEndian.PutUint16(v4[6:], 0x4000) // "do not fragment" is fine
	if c, _, err := Split(v4); err != nil || c.String() != "2.2.2.2" {
		t.Error(c, err)
	}
}

func FuzzPacket(f *testing.F) {
	msg := message(f, nil)
	udp := append([]byte{0, 53, 1, 1, 0, 0, 0, 0}, msg...)
	f.Add(packet6(17, udp))
	f.Add(append([]byte{0x45, 0, 0, 0, 0, 0, 0, 0, 64, 17, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2}, udp...))
	f.Add(append([]byte{0x46, 0, 0, 0, 0, 0, 0, 0, 64, 6, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2}, udp...))
	f.Fuzz(func(t *testing.T, b []byte) {
		var a Answer
		_, m, err := Split(b)
		if err != nil {
			m = b
		}
		if Parse(m, &a) == nil && (!wire.ValidHost(a.Name) || len(a.Addrs) == 0 || len(a.Addrs) > maxRecords || a.TTL < 0) {
			t.Errorf("%+v", a)
		}
	})
}
