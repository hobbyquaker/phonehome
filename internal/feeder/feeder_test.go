package feeder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/hobbyquaker/phonehome/internal/ctnl"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// table is an invented kernel.
type table struct {
	noAcct bool
	flows  []ctnl.Flow
	neigh  []ctnl.Neighbour
	addrs  []ctnl.Address
	err    error
	cut    int // the dump fails after so many
	each   func()
}

func (t *table) Accounting() (bool, error) { return !t.noAcct, nil }
func (t *table) Count() (int, error)       { return len(t.flows), nil }
func (t *table) Dump(f func(*ctnl.Flow) bool) error {
	for i := range t.flows {
		if t.err != nil && i == t.cut {
			return t.err
		}
		if t.each != nil {
			t.each()
		}
		x := t.flows[i]
		if !f(&x) {
			return nil
		}
	}
	return nil
}
func (t *table) Neighbours() ([]ctnl.Neighbour, error) { return t.neigh, nil }
func (t *table) Addresses() ([]ctnl.Address, error)    { return t.addrs, nil }

var ip = netip.MustParseAddr

var (
	tv    = MAC{0, 0, 0x5e, 0, 0x53, 1}
	phone = MAC{0, 0, 0x5e, 0, 0x53, 2}
)

func newTable() *table {
	return &table{
		addrs: []ctnl.Address{{Interface: "wan", Prefix: netip.MustParsePrefix("192.0.2.1/24")}, {Interface: "media", Prefix: netip.MustParsePrefix("10.0.2.1/24")},
			{Interface: "media", Prefix: netip.MustParsePrefix("2001:db8:2::1/64")}, {Interface: "lan", Prefix: netip.MustParsePrefix("10.0.1.1/24")}},
		neigh: []ctnl.Neighbour{{Interface: "media", Addr: ip("10.0.2.5"), MAC: tv}, {Interface: "media", Addr: ip("2001:db8:2::abcd"), MAC: tv}, {Interface: "lan", Addr: ip("10.0.1.9"), MAC: phone}},
	}
}

func flow(id uint32, src, dst string, port uint16, up, down uint64) ctnl.Flow {
	return ctnl.Flow{ID: id, Proto: 6, OrigSrc: ip(src), OrigDst: ip(dst), ReplySrc: ip(dst), SrcPort: uint16(id) + 1000, DstPort: port, Counted: true, OrigBytes: up, ReplyBytes: down}
}

var testNets = []Network{{"media", "media", wire.Services}, {"lan", "lan", wire.Services}}

func collector(t *table) *Collector {
	c := NewCollector(t, testNets, Limits{Entries: 1000, Time: time.Second, Sums: 100})
	c.SetLevels(map[MAC]wire.Level{tv: wire.Services})
	return c
}

func round(t *testing.T, c *Collector) *wire.Report {
	t.Helper()
	if err := c.Round(); err != nil {
		t.Fatal(err)
	}
	r := c.Take(nil)
	r.Run, r.Seq, r.From, r.To = strings.Repeat("a", 16), 1, 100, 160
	if err := r.Check(); err != nil {
		t.Fatal("the server would refuse this:", err)
	}
	return r
}

func total(r *wire.Report) (up, down uint64) {
	for _, x := range r.Rows {
		up, down = up+x.Up, down+x.Down
	}
	return
}

func want(t *testing.T, r *wire.Report, up, down uint64) {
	t.Helper()
	if u, d := total(r); u != up || d != down {
		t.Errorf("up %d down %d, want %d %d: %+v", u, d, up, down, r.Rows)
	}
}

func TestRounds(t *testing.T) {
	k := newTable()
	c := collector(k)
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, 5000, 9000)}
	want(t, round(t, c), 0, 0) // what was before the start is not ours
	k.flows[0].OrigBytes, k.flows[0].ReplyBytes = 5100, 9900
	k.flows = append(k.flows, flow(2, "10.0.2.5", "198.18.1.77", 443, 10, 20))
	r := round(t, c)
	want(t, r, 110, 920)
	if len(r.Rows) != 1 || r.Rows[0].Net != "198.18.1.0/24" || r.Rows[0].Class != "web" || r.Rows[0].Conns != 2 {
		t.Errorf("%+v", r.Rows)
	}
	want(t, round(t, c), 0, 0)
	// Ended and gone; the other one has its counters set back, or its number was given away again.
	k.flows = k.flows[:1]
	k.flows[0].OrigBytes, k.flows[0].ReplyBytes = 7, 8
	want(t, round(t, c), 7, 8)
}

func TestSides(t *testing.T) {
	k := newTable()
	c := collector(k)
	round(t, c)
	redirected := flow(5, "10.0.2.5", "198.18.1.1", 53, 1000, 1000)
	redirected.ReplySrc = ip("10.0.2.1") // our own DNS answered instead
	in := flow(6, "198.18.9.9", "192.0.2.1", 443, 40, 300)
	in.ReplySrc = ip("10.0.2.5") // forwarded to the inside
	k.flows = []ctnl.Flow{
		flow(1, "10.0.2.5", "10.0.1.9", 80, 1e6, 1e6),    // inside the house
		flow(2, "10.0.2.5", "239.1.1.1", 80, 1e6, 1e6),   // multicast
		flow(3, "192.0.2.1", "198.18.1.1", 80, 1e6, 1e6), // the router itself
		flow(4, "10.0.2.1", "198.18.1.1", 80, 1e6, 1e6),
		redirected, in,
		flow(7, "2001:db8:2::abcd", "2001:2:0:1::5", 443, 11, 22),
		flow(8, "10.0.2.99", "198.18.1.1", 443, 500, 600), // nobody knows this address
	}
	r := round(t, c)
	want(t, r, 300+11, 40+22)
	if len(r.Devices) != 1 || r.Devices[0].MAC != tv.String() || r.Devices[0].IP != "10.0.2.5" {
		t.Errorf("IPv4 and IPv6 are one device: %+v", r.Devices)
	}
	if r.Status.UnknownUp != 500 || r.Status.UnknownDown != 600 {
		t.Errorf("%+v", r.Status)
	}
	for _, x := range r.Rows {
		if x.Class == "inbound" && (x.Up != 300 || x.Net != "198.18.9.0/24") || x.Class == "web" && x.Net != "2001:2::/48" {
			t.Errorf("%+v", x)
		}
	}
}

func TestLevels(t *testing.T) {
	k := newTable()
	c := NewCollector(k, testNets, DefaultLimits)
	round(t, c)
	step := func(up uint64) *wire.Report {
		k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, up, 0), flow(2, "10.0.1.9", "198.18.1.1", 443, up, 0), flow(3, "10.0.1.9", "198.18.2.1", 22, up, 0)}
		return round(t, c)
	}
	// Nothing heard from the server: sums only.
	for _, x := range step(10).Rows {
		if x.Net != "" || x.Class != "" {
			t.Errorf("a destination without permission: %+v", x)
		}
	}
	c.SetLevels(map[MAC]wire.Level{tv: wire.Services})
	r := step(20)
	if len(r.Rows) != 2 {
		t.Fatalf("%+v", r.Rows)
	}
	for _, x := range r.Rows {
		if dev := r.Devices[x.Dev].MAC; (dev == tv.String()) != (x.Net != "") {
			t.Errorf("%s: %+v", dev, x)
		}
	}
	c.SetLevels(map[MAC]wire.Level{tv: wire.Services, phone: wire.Off})
	if r = step(30); len(r.Rows) != 1 || len(r.Devices) != 1 {
		t.Errorf("off means not even seen: %+v", r)
	}
	// On again: the time in between is not caught up in one lump.
	c.SetLevels(map[MAC]wire.Level{})
	want(t, step(31), 3, 0)
	// The configuration on the router has the last word.
	c.nets = []Network{{"media", "media", wire.Totals}, {"lan", "lan", wire.Off}}
	c.SetLevels(map[MAC]wire.Level{tv: wire.Services, phone: wire.Services})
	if r = step(40); len(r.Rows) != 1 || r.Rows[0].Net != "" {
		t.Errorf("%+v", r.Rows)
	}
}

func TestTableFull(t *testing.T) {
	k := newTable()
	c := collector(k)
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, 100, 0)}
	round(t, c)
	for i := range 1500 {
		k.flows = append(k.flows, flow(uint32(100+i), "10.0.2.5", "198.18.1.1", uint16(i+1), 1, 0))
	}
	k.each = func() { t.Fatal("a table that is too large must not be read") }
	r := round(t, c)
	if r.Status.Skipped != 1 || r.Status.Entries != 1501 {
		t.Errorf("%+v", r.Status)
	}
	// Afterwards the long connection continues where it was.
	k.each, k.flows = nil, k.flows[:1]
	k.flows[0].OrigBytes = 170
	want(t, round(t, c), 70, 0)
}

func TestTimeLimit(t *testing.T) {
	k := newTable()
	c := collector(k)
	for i := range 600 {
		k.flows = append(k.flows, flow(uint32(i), "10.0.2.5", "198.18.1.1", 443, 10, 0))
	}
	round(t, c)
	clock := time.Now()
	c.mono = func() time.Time { return clock }
	k.each = func() { clock = clock.Add(3 * time.Millisecond) } // after 256 entries: 768 ms, after 512: over a second
	for i := range k.flows {
		k.flows[i].OrigBytes = 11
	}
	r := round(t, c)
	if r.Status.Aborted != 1 {
		t.Errorf("%+v", r.Status)
	}
	up, _ := total(r)
	k.each = nil
	rest, _ := total(round(t, c))
	if up+rest != 600 || rest == 0 {
		t.Errorf("%d and %d: the rest comes in the next round, nothing twice", up, rest)
	}
}

func TestErrorInTheMiddle(t *testing.T) {
	k := newTable()
	c := collector(k)
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, 1, 0), flow(2, "10.0.2.5", "198.18.1.1", 443, 1, 0)}
	round(t, c)
	k.flows[0].OrigBytes, k.flows[1].OrigBytes = 11, 11
	k.err, k.cut = errors.New("boom"), 1
	if c.Round() == nil {
		t.Fatal("the error is lost")
	}
	k.err = nil
	r := round(t, c)
	want(t, r, 20, 0)
	if r.Status.Failed != 1 {
		t.Errorf("%+v", r.Status)
	}
}

func TestMemoryLimit(t *testing.T) {
	k := newTable()
	c := collector(k)
	round(t, c)
	c.limits.Entries = 1000
	for i := range 1000 {
		k.flows = append(k.flows, flow(uint32(i), "10.0.2.5", "198.18.1.1", 443, 5, 0))
	}
	round(t, c)
	// Connections that come and go while rounds are cut off could pile up; then it starts anew instead of guessing.
	c.limits.Entries = 700
	k.flows = k.flows[:600]
	for i := range k.flows {
		k.flows[i].ID += 5000
	}
	r := round(t, c)
	if r.Status.Restarts != 1 || len(c.conns) != 0 {
		t.Errorf("%+v, %d kept", r.Status, len(c.conns))
	}
	want(t, round(t, c), 0, 0)
}

func TestManyDestinations(t *testing.T) {
	k := newTable()
	c := collector(k)
	round(t, c)
	for i := range 900 {
		k.flows = append(k.flows, flow(uint32(i), "10.0.2.5", netip.AddrFrom4([4]byte{198, 18, byte(i % 250), 1}).String(), uint16(20+i%10), 5, 0))
	}
	r := round(t, c)
	want(t, r, 4500, 0)
	many := false
	for _, x := range r.Rows {
		many = many || x.Net == wire.Many
	}
	if len(r.Rows) > 100+len(classNames) || !many {
		t.Errorf("%d rows, many: %t", len(r.Rows), many)
	}
}

func TestWithoutCounters(t *testing.T) {
	k := newTable()
	k.noAcct = true
	c := collector(k)
	round(t, c)
	f := flow(1, "10.0.2.5", "198.18.1.1", 443, 0, 0)
	f.Counted = false
	k.flows = []ctnl.Flow{f}
	r := round(t, c)
	if r.Status.Acct || r.Status.Uncounted != 1 || len(r.Rows) != 0 || len(r.Devices) != 1 {
		t.Errorf("it must say that nothing is counted, not that nothing was sent: %+v", r)
	}
}

func TestEndMessages(t *testing.T) {
	k := newTable()
	c := collector(k)
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, 100, 0)}
	c.Ended([]ctnl.Flow{flow(9, "10.0.2.5", "198.18.1.1", 443, 1e9, 0)}) // before the first round: nobody knows since when
	round(t, c)
	c.Ended([]ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, 150, 1), flow(2, "10.0.2.5", "198.18.3.1", 443, 7, 1)})
	k.flows = nil
	r := round(t, c)
	want(t, r, 57, 2)
	if r.Status.LateUp != 57 {
		t.Errorf("%+v", r.Status)
	}
	// The message comes after a round that has already missed the connection.
	k.flows = []ctnl.Flow{flow(3, "10.0.2.5", "198.18.1.1", 443, 10, 0)}
	want(t, round(t, c), 10, 0)
	k.flows = nil
	round(t, c)
	c.Ended([]ctnl.Flow{flow(3, "10.0.2.5", "198.18.1.1", 443, 12, 0)})
	want(t, round(t, c), 2, 0)
}

// answer builds an IPv4 packet with a DNS answer for a client.
func answer(client, name string, ttl uint32, addrs ...string) []byte {
	n := dnsmessage.MustNewName(name + ".")
	alias := dnsmessage.MustNewName("edge.cdn.example.")
	typ := dnsmessage.TypeA
	if ip(addrs[0]).Is6() {
		typ = dnsmessage.TypeAAAA
	}
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Questions: []dnsmessage.Question{{Name: n, Type: typ, Class: dnsmessage.ClassINET}},
		Answers: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: n, Class: dnsmessage.ClassINET, TTL: ttl}, Body: &dnsmessage.CNAMEResource{CNAME: alias}}}}
	for _, a := range addrs {
		h := dnsmessage.ResourceHeader{Name: alias, Class: dnsmessage.ClassINET, TTL: ttl}
		if x := ip(a); x.Is4() {
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AResource{A: x.As4()}})
		} else {
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AAAAResource{AAAA: x.As16()}})
		}
	}
	body, err := m.Pack()
	if err != nil {
		panic(err)
	}
	to := ip(client).As4()
	p := append([]byte{0x45, 0, 0, 0, 0, 0, 0, 0, 64, 17, 0, 0, 10, 0, 2, 1}, to[:]...)
	return append(append(p, 0, 53, 0xc0, 0, 0, 0, 0, 0), body...)
}

func hosts(r *wire.Report) string {
	var out []string
	for _, x := range r.Rows {
		out = append(out, strings.Join(x.Hosts, "|"))
	}
	return strings.Join(out, " ")
}

func TestNames(t *testing.T) {
	k := newTable()
	c := collector(k)
	now := time.Now()
	c.SetClock(func() time.Time { return now })
	c.Packet(answer("10.0.2.5", "too.early.example", 60, "198.18.1.1")) // the device is not known yet
	round(t, c)
	c.Packet(answer("10.0.2.5", "API.vendor.example", 60, "198.18.1.1", "198.18.1.2"))
	c.Packet(answer("10.0.2.5", "v6.vendor.example", 60, "2001:2:0:1::5"))
	c.Packet(answer("10.0.1.9", "secret.of.a.person.example", 60, "198.18.2.1"))
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.2", 443, 1, 0), flow(2, "10.0.1.9", "198.18.2.1", 443, 1, 0)}
	r := round(t, c)
	raw, _ := json.Marshal(r)
	if !strings.Contains(string(raw), `"api.vendor.example"`) || strings.Contains(string(raw), "person") || strings.Contains(string(raw), "edge") {
		t.Error(string(raw))
	}
	for id := range c.textID {
		if strings.Contains(id, "person") {
			t.Error("the name a phone asked for is in the memory of the feeder")
		}
	}
	// The connection keeps its name after the DNS answer has run out; a new one gets none.
	now = now.Add(20 * time.Minute)
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.2", 443, 5, 0)}
	if h := hosts(round(t, c)); h != "api.vendor.example" {
		t.Errorf("%q", h)
	}
	k.flows = append(k.flows, flow(3, "10.0.2.5", "198.18.1.1", 443, 5, 0))
	if h := hosts(round(t, c)); h != "" {
		t.Errorf("%q", h)
	}
	if len(c.names) != 0 {
		t.Error("old names are kept:", len(c.names))
	}
	// IPv6.
	c.Packet(answer("10.0.2.5", "v6.vendor.example", 60, "2001:2:0:1::5"))
	k.flows = append(k.flows, flow(4, "2001:db8:2::abcd", "2001:2:0:1::5", 443, 5, 0))
	if h := hosts(round(t, c)); h != "v6.vendor.example" {
		t.Errorf("%q", h)
	}
}

func TestSharedAddress(t *testing.T) {
	k := newTable()
	c := collector(k)
	round(t, c)
	c.Packet(answer("10.0.2.5", "video.one.example", 60, "198.18.1.1"))
	c.Packet(answer("10.0.2.5", "ads.two.example", 60, "198.18.1.1"))
	c.Packet(answer("10.0.2.5", "video.one.example", 60, "198.18.1.1"))
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, 1, 0)}
	if h := hosts(round(t, c)); h != "ads.two.example|video.one.example" {
		t.Errorf("both must be named: %q", h)
	}
}

func TestDeviceTurnsPrivate(t *testing.T) {
	k := newTable()
	c := collector(k)
	round(t, c)
	c.Packet(answer("10.0.2.5", "video.one.example", 60, "198.18.1.1"))
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, 1, 0)}
	if err := c.Round(); err != nil {
		t.Fatal(err)
	}
	waiting := round(t, c)
	b := Buffer{Max: 100}
	b.Add(waiting)
	k.flows[0].OrigBytes = 5
	if err := c.Round(); err != nil {
		t.Fatal(err)
	}
	reduced := c.SetLevels(map[MAC]wire.Level{})
	b.Reduce(reduced)
	r := round(t, c)
	want(t, r, 4, 0)
	raw, _ := json.Marshal([]any{r, b.Next()})
	if strings.Contains(string(raw), "video") || strings.Contains(string(raw), "198.18") || len(c.names) != 0 {
		t.Error("details of a device that is a person's now:", string(raw))
	}
}

func TestNameFlood(t *testing.T) {
	k := newTable()
	c := collector(k)
	round(t, c)
	for i := range maxTexts + 500 {
		c.Packet(answer("10.0.2.5", fmt.Sprintf("h%d.example", i), 60, "198.18.1.1"))
	}
	if len(c.textID) > maxTexts || len(c.names) != 1 || c.st.LostNames < 400 {
		t.Error(len(c.textID), len(c.names), c.st.LostNames)
	}
}

func TestBuffer(t *testing.T) {
	b := Buffer{Max: 50}
	mk := func(at int64, rows int) *wire.Report {
		r := &wire.Report{From: at - 60, To: at, Devices: []wire.Device{{MAC: tv.String(), Net: "media"}}}
		for i := range rows {
			r.Rows = append(r.Rows, wire.Row{Net: netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 18, byte(i), 0}), 24).String(), Class: "web", Up: 1})
		}
		return r
	}
	b.Add(mk(3000, 2))
	first := b.Next()
	b.Add(mk(3060, 2)) // the first may have arrived, so it is not touched
	b.Add(mk(3120, 3))
	if first != b.Next() || len(first.Rows) != 2 || b.Len() != 2 || len(b.list[1].Rows) != 3 || b.list[1].Rows[0].Up != 2 || b.list[1].From != 3000 || b.list[1].To != 3120 {
		t.Errorf("%+v", b.list)
	}
	for i := range 20 {
		b.Add(mk(3600+int64(i)*300, 5))
	}
	if b.size > 50 || b.Len() > 9 {
		t.Error(b.size, b.Len())
	}
	if r := b.Next(); r.Status.LostReports == 0 {
		t.Error("the loss is not reported")
	}
	size := 0
	for _, r := range b.list {
		size += weight(r)
	}
	if size != b.size {
		t.Error("the size is wrong:", size, b.size)
	}
}

func service(t *testing.T, k *table, h http.HandlerFunc) *Service {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := NewClient(srv.URL, "secret", "")
	if err != nil {
		t.Fatal(err)
	}
	return New(k, c, Options{Networks: testNets, Limits: DefaultLimits, Every: time.Minute, Buffer: 1000}, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestDelivery(t *testing.T) {
	var status atomic.Int64
	status.Store(200)
	reply := `{"levels":{"` + tv.String() + `":"services"}}`
	var got []wire.Report
	k := newTable()
	s := service(t, k, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("token")
		}
		var x wire.Report
		if err := json.NewDecoder(r.Body).Decode(&x); err != nil || x.Check() != nil {
			t.Error(err, x.Check())
		}
		w.WriteHeader(int(status.Load()))
		if status.Load() == 200 {
			got = append(got, x)
		}
		io.WriteString(w, reply) //nolint:errcheck
	})
	ctx := context.Background()
	s.Tick()
	if err := s.Deliver(ctx); err != nil || len(got) != 1 || !s.Collector.haveLevels {
		t.Fatal(err, got)
	}
	k.flows = []ctnl.Flow{flow(1, "10.0.2.5", "198.18.1.1", 443, 10, 0)}
	for _, code := range []int64{500, 503, 401, 507, 302} {
		status.Store(code)
		k.flows[0].OrigBytes += 10
		s.Tick()
		if s.Deliver(ctx) == nil {
			t.Error(code, "is no success")
		}
	}
	status.Store(200)
	reply = `<html>` // of no use, but the report has arrived
	if err := s.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	var up uint64
	seq := map[uint64]bool{}
	for _, r := range got {
		u, _ := total(&r)
		up += u
		if seq[r.Seq] {
			t.Error("a number twice")
		}
		seq[r.Seq] = true
	}
	if up != 60 || s.buf.Len() != 0 || s.Collector.levels[tv] != wire.Services {
		t.Errorf("%d bytes, %d waiting", up, s.buf.Len())
	}
	// A report the server calls broken is dropped, it would block all others.
	status.Store(400)
	s.Tick()
	if err := s.Deliver(ctx); err != nil || s.buf.Len() != 0 {
		t.Error(err)
	}
	status.Store(200)
	s.Tick()
	if err := s.Deliver(ctx); err != nil || got[len(got)-1].Status.LostReports != 1 {
		t.Errorf("%v %+v", err, got[len(got)-1].Status)
	}
}

func TestReplies(t *testing.T) {
	for _, bad := range []string{``, `[]`, `{}`, `{"levels":{"x":"off"}}`, `{"levels":{"` + tv.String() + `":"everything"}}`, `{"levels":null}`, strings.Repeat(" ", wire.MaxReply+1)} {
		if _, err := parseReply([]byte(bad)); err == nil {
			t.Errorf("%.40q accepted", bad)
		}
	}
	if l, err := parseReply([]byte(`{"levels":{}}`)); err != nil || l == nil {
		t.Error("an empty list is an answer:", err)
	}
}

func TestClockJump(t *testing.T) {
	s := service(t, newTable(), nil)
	at := moment{time.Unix(1e9, 0), time.Hour}
	s.stamp(&wire.Report{}, at)
	for _, jump := range []time.Duration{0, 3 * time.Hour, -48 * time.Hour} {
		at = moment{at.wall.Add(time.Minute + jump), at.run + time.Minute}
		r := &wire.Report{}
		if s.stamp(r, at); r.Status.ClockJump != int64(jump.Seconds()) || r.To-r.From != 60 || r.To != at.wall.Unix() {
			t.Errorf("%s: %+v", jump, r)
		}
	}
}

func TestLeases(t *testing.T) {
	m := parseLeases(strings.NewReader("1 00:00:5E:00:53:01 10.0.2.5 tv-livingroom 01:x\n1 00:00:5e:00:53:02 10.0.1.9 * x\nduid 00:01\n1 1234 2001:db8::1 v6 x\n\x00\xff garbage\n"))
	if len(m) != 1 || m["00:00:5e:00:53:01"] != "tv-livingroom" {
		t.Error(m)
	}
}

func TestConfig(t *testing.T) {
	token := t.TempDir() + "/token"
	writeFile(t, token, strings.Repeat("x", 32))
	good := map[string]string{"PHF_SERVER": "https://phonehome.example.org", "PHF_TOKEN_FILE": token, "PHF_INTERFACES": "eth0.2=media, eth0=lan:totals", "PHF_DNS_INTERFACES": "eth0.2"}
	c, err := LoadConfig(func(k string) string { return good[k] })
	if err != nil || len(c.Networks) != 2 || c.Networks[1].Limit != wire.Totals || !c.Events || len(c.DNS) != 1 {
		t.Fatal(err, c)
	}
	for k, v := range map[string]string{"PHF_SERVER": "http://phonehome.example.org", "PHF_TOKEN_FILE": "/nonexistent", "PHF_INTERFACES": "eth0", "PHF_DNS_INTERFACES": "eth9",
		"PHF_MAX_CONNECTIONS": "1000000000", "PHF_EVENTS": "yes"} {
		if _, err := LoadConfig(func(x string) string {
			if x == k {
				return v
			}
			return good[x]
		}); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s: %v", k, v, err)
		}
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
