package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hobbyquaker/phonehome/internal/db"
	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/notify"
	"github.com/hobbyquaker/phonehome/internal/operators"
	"github.com/hobbyquaker/phonehome/internal/rules"
	"github.com/hobbyquaker/phonehome/internal/sim"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

type silent struct{}

func (silent) Name() string                               { return "test" }
func (silent) Outside() bool                              { return true }
func (silent) To() string                                 { return "x" }
func (silent) Send(context.Context, string, string) error { return nil }

type bench struct {
	*Service
	t   *testing.T
	st  *store.Store
	now time.Time
	seq uint64
	dir string
}

func setup(t *testing.T, max int64, opt Options) *bench {
	t.Helper()
	b := &bench{t: t, now: time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC), dir: t.TempDir()}
	d, err := db.Open(context.Background(), filepath.Join(b.dir, "db"), max)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	b.st = store.New(d)
	berlin, _ := time.LoadLocation("Europe/Berlin")
	b.st.Configure(berlin, max)
	ops := filepath.Join(b.dir, "ops")
	if err := os.WriteFile(ops, []byte(sim.Operators), 0o600); err != nil {
		t.Fatal(err)
	}
	opt.Now, opt.Keep = func() time.Time { return b.now }, store.DefaultKeep
	b.open(ops, opt)
	return b
}

func (b *bench) open(ops string, opt Options) {
	b.t.Helper()
	rs, err := rules.Load("")
	if err != nil {
		b.t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if b.Service, err = New(context.Background(), b.st, rs, operators.Open(ops), nil, notify.New(b.st, log, func() {}, silent{}), log, opt); err != nil {
		b.t.Fatal(err)
	}
}

const (
	tvMAC    = "00:00:5e:00:53:01"
	phoneMAC = "02:00:5e:00:53:02"
	pcMAC    = "00:00:5e:00:53:03"
	guestMAC = "00:00:5e:00:53:04"
)

func (b *bench) report(rows ...wire.Row) *wire.Report {
	b.seq++
	return &wire.Report{V: 1, Run: strings.Repeat("ab", 8), Seq: b.seq, From: b.now.Unix() - 60, To: b.now.Unix(), Status: wire.Status{Acct: true},
		Devices: []wire.Device{{MAC: tvMAC, Net: "media", IP: "10.0.2.5", Name: "tv"}, {MAC: phoneMAC, Net: "media"}, {MAC: pcMAC, Net: "lan"}}, Rows: rows}
}

func (b *bench) apply(r *wire.Report) map[string]string {
	b.t.Helper()
	if err := r.Check(); err != nil {
		b.t.Fatal(err)
	}
	l, err := b.Apply(context.Background(), r)
	if err != nil {
		b.t.Fatal(err)
	}
	return l
}

func (b *bench) one(q string, args ...any) int64 {
	b.t.Helper()
	var n *int64
	if err := b.st.DB().QueryRow(q, args...).Scan(&n); err != nil {
		b.t.Fatal(q, err)
	}
	if n == nil {
		return 0
	}
	return *n
}

func (b *bench) exec(list ...string) {
	b.t.Helper()
	for _, q := range list {
		if _, err := b.st.DB().Exec(q); err != nil {
			b.t.Fatal(q, err)
		}
	}
}

func (b *bench) kind(mac, kind string) {
	b.t.Helper()
	if err := b.SetDevice(context.Background(), b.info[mac].ID, "", kind); err != nil {
		b.t.Fatal(err)
	}
}

func web(dev int, net string, up uint64, hosts ...string) wire.Row {
	return wire.Row{Dev: dev, Net: net, Class: "web", Hosts: hosts, Up: up, Down: 2 * up, Conns: 1}
}

func TestPrivacy(t *testing.T) {
	b := setup(t, 0, Options{NetKinds: map[string]string{"guests": "guest"}})
	// A feeder that sends more than it may: nothing of it is stored for devices without permission.
	levels := b.apply(b.report(web(0, "198.18.3.0/24", 10, "tv.secret.example"), web(1, "198.18.3.0/24", 10, "phone.secret.example"), web(2, "198.18.3.0/24", 10, "pc.secret.example")))
	if len(levels) != 0 {
		t.Error("unknown devices count as a person's:", levels)
	}
	if n := b.one(`SELECT count(*) FROM hostnames`) + b.one(`SELECT count(*) FROM contacts`) + b.one(`SELECT count(*) FROM sumsday WHERE dest != 1`); n != 0 {
		t.Error("details of unknown devices:", n)
	}
	b.kind(tvMAC, "tv")
	levels = b.apply(b.report(web(0, "198.18.3.0/24", 10, "a.netflix.com"), web(1, "198.18.3.0/24", 10, "phone.secret.example")))
	if len(levels) != 1 || levels[tvMAC] != "services" {
		t.Error(levels)
	}
	if b.one(`SELECT count(*) FROM hostnames WHERE name LIKE '%secret%'`) != 0 || b.one(`SELECT count(*) FROM hosts`) != 1 {
		t.Error("host names")
	}
	// Guests: not even a row.
	r := b.report(wire.Row{Dev: 0, Up: 5, Conns: 1})
	r.Devices = []wire.Device{{MAC: guestMAC, Net: "guests", Name: "guest-phone"}}
	if l := b.apply(r); l[guestMAC] != "off" || b.one(`SELECT count(*) FROM devices WHERE mac = ?`, guestMAC) != 0 {
		t.Error(l)
	}
	// The TV becomes a person's device: the past is folded too.
	before := b.one(`SELECT sum(up) FROM sumsday`)
	b.kind(tvMAC, "phone")
	if b.one(`SELECT count(*) FROM hosts`)+b.one(`SELECT count(*) FROM hostnames`)+b.one(`SELECT count(*) FROM contacts`)+b.one(`SELECT count(*) FROM sums5 WHERE dest != 1`)+
		b.one(`SELECT count(*) FROM sums60 WHERE dest != 1`)+b.one(`SELECT count(*) FROM sumsday WHERE dest != 1`) != 0 {
		t.Error("details are left")
	}
	if after := b.one(`SELECT sum(up) FROM sumsday`); after != before {
		t.Error("the sum has changed:", before, after)
	}
	// A whole kind is switched off.
	if err := b.SetLevels(context.Background(), map[string]wire.Level{"phone": wire.Off}); err != nil {
		t.Fatal(err)
	}
	if b.one(`SELECT count(*) FROM sumsday s JOIN devices d ON d.id = s.device WHERE d.mac IN (?, ?)`, tvMAC, phoneMAC) != 0 {
		t.Error("sums of devices that are off")
	}
	if l := b.apply(b.report(web(0, "198.18.3.0/24", 10), web(1, "198.18.3.0/24", 10))); l[phoneMAC] != "off" {
		t.Error(l)
	}
	if b.one(`SELECT count(*) FROM devices WHERE mac = ?`, phoneMAC) != 0 {
		t.Error("a device that is off came back")
	}
}

func TestTwice(t *testing.T) {
	b := setup(t, 0, Options{})
	r := b.report(wire.Row{Dev: 0, Up: 100, Down: 1, Conns: 1})
	b.apply(r)
	b.apply(r) // our answer got lost
	if n := b.one(`SELECT sum(up) FROM sumsday`); n != 100 {
		t.Error(n)
	}
	r.Run = strings.Repeat("cd", 8) // the feeder has started again and counts from one
	b.apply(r)
	if n := b.one(`SELECT sum(up) FROM sumsday`); n != 200 {
		t.Error(n)
	}
}

func TestClock(t *testing.T) {
	b := setup(t, 0, Options{})
	hour := b.now.Unix() / 3600
	for _, off := range []time.Duration{30 * 24 * time.Hour, -400 * 24 * time.Hour} {
		r := b.report(wire.Row{Dev: 0, Up: 1, Conns: 1})
		r.To += int64(off.Seconds())
		r.From += int64(off.Seconds())
		b.apply(r)
		if s, _ := b.Status(); !s.Clock {
			t.Error(off, "is not noticed")
		}
	}
	if n := b.one(`SELECT count(*) FROM sums60 WHERE slot NOT BETWEEN ? AND ?`, hour-1, hour); n != 0 {
		t.Error("sums far away in time")
	}
	r := b.report(wire.Row{Dev: 0, Up: 1, Conns: 1}) // delivered late after an outage: that is right
	r.To -= 5 * 3600
	r.From -= 5 * 3600
	b.apply(r)
	if s, _ := b.Status(); s.Clock || b.one(`SELECT sum(up) FROM sums60 WHERE slot = ?`, (b.now.Unix()-5*3600-30)/3600) != 1 {
		t.Error("a late report must keep its time")
	}
}

func TestDaysInSummerAndWinter(t *testing.T) {
	b := setup(t, 0, Options{})
	for _, c := range [][2]string{{"2026-10-24T21:59:00Z", "2026-10-24"}, {"2026-10-24T22:01:00Z", "2026-10-25"}, {"2026-10-25T22:59:00Z", "2026-10-25"}, {"2026-10-25T23:01:00Z", "2026-10-26"}} {
		at, _ := time.Parse(time.RFC3339, c[0])
		if got := b.st.DayStart(b.st.Day(at)).Format("2006-01-02"); got != c[1] {
			t.Errorf("%s is in %s", c[0], got)
		}
	}
}

func TestHostLimit(t *testing.T) {
	b := setup(t, 0, Options{})
	b.apply(b.report())
	b.kind(tvMAC, "tv")
	for i := range 5 {
		var rows []wire.Row
		for j := range 60 {
			rows = append(rows, web(0, "198.18.3.0/24", 1, fmt.Sprintf("h%d.vendor.example", i*60+j)))
		}
		b.apply(b.report(rows...))
	}
	if n := b.one(`SELECT count(DISTINCT host) FROM hosts`); n != MaxHostsPerDay+1 {
		t.Error(n, "names")
	}
	if n := b.one(`SELECT sum(up) FROM hosts`); n != 300 {
		t.Error("the further ones are not counted:", n)
	}
	if n := b.one(`SELECT sum(h.up) FROM hosts h JOIN hostnames n ON n.id = h.host WHERE n.name = ''`); n != 200 {
		t.Error("further ones:", n)
	}
}

func (b *bench) events(rule string) []Event {
	b.t.Helper()
	list, err := b.Events(context.Background(), 0, 100)
	if err != nil {
		b.t.Fatal(err)
	}
	var out []Event
	for _, e := range list {
		if e.Rule == rule {
			out = append(out, e)
		}
	}
	return out
}

// learned has a TV that has sent about 1 MB an hour for some days, and the learning is over.
func learned(t *testing.T, opt Options) *bench {
	b := setup(t, 0, opt)
	b.apply(b.report())
	b.kind(tvMAC, "tv")
	for range 10 * 24 {
		b.now = b.now.Add(time.Hour)
		b.apply(b.report(web(0, "198.18.3.0/24", 1e6, "a.netflix.com")))
	}
	if err := b.EndLearning(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := b.one(`SELECT count(*) FROM events`); n != 0 {
		t.Fatal(n, "events from an ordinary week")
	}
	b.now = b.now.Add(time.Hour)
	return b
}

func TestNewDevice(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	r := b.report()
	r.Devices = append(r.Devices, wire.Device{MAC: "00:00:5e:00:53:99", Net: "media"}, wire.Device{MAC: "0a:00:5e:00:53:98", Net: "media"})
	b.apply(r)
	b.apply(b.report())
	e := b.events(RuleNewDevice)
	if len(e) != 1 || e[0].Message != "sent" || b.one(`SELECT count(*) FROM messages`) != 1 {
		t.Errorf("one event, none for the made-up address: %+v", e)
	}
	var body string
	b.st.DB().QueryRow(`SELECT title || body FROM messages`).Scan(&body) //nolint:errcheck
	if strings.Contains(body, "53:99") || strings.Contains(body, "media") {
		t.Error("the message that leaves the house names the device:", body)
	}
}

func TestUpload(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	b.apply(b.report(web(0, "198.18.3.0/24", 150e6))) // a lot, but below the threshold
	if len(b.events(RuleUpload)) != 0 {
		t.Fatal("too early")
	}
	b.apply(b.report(web(0, "198.18.8.0/24", 100e6)))
	b.apply(b.report(web(0, "198.18.8.0/24", 400e6)))
	e := b.events(RuleUpload)
	if len(e) != 1 || e[0].Data.Up != 650e6 || e[0].Data.Usual != 1e6 || e[0].Message != "sent" {
		t.Fatalf("%+v", e)
	}
	// The next day the same: still not usual, because nobody has said so.
	b.now = b.now.Add(24 * time.Hour)
	b.apply(b.report(web(0, "198.18.8.0/24", 650e6)))
	if e = b.events(RuleUpload); len(e) != 2 || e[0].Data.Usual != 1e6 {
		t.Fatalf("%+v", e)
	}
	for _, x := range e {
		if err := b.Settle(context.Background(), x.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	b.now = b.now.Add(24 * time.Hour)
	b.apply(b.report(web(0, "198.18.8.0/24", 650e6)))
	if len(b.events(RuleUpload)) != 2 {
		t.Error("it was said to be in order")
	}
}

func TestNewDestination(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	b.apply(b.report(web(0, "198.18.8.0/24", 4000, "x.cam.example"), web(0, "198.18.10.0/24", 100), web(0, "198.18.3.0/24", 1)))
	b.apply(b.report(web(0, "198.18.8.0/24", 4000)))
	e := b.events(RuleNewDest)
	if len(e) != 1 || len(e[0].Data.Items) != 2 || e[0].Message != "" || b.one(`SELECT count(*) FROM messages`) != 0 {
		t.Fatalf("one event for a device and day, no message: %+v", e)
	}
	b.now = b.now.Add(24 * time.Hour)
	b.apply(b.report(web(0, "198.18.8.0/24", 4000), web(0, "198.18.12.0/24", 1)))
	if len(b.events(RuleNewDest)) != 2 {
		t.Error("only what is new is new")
	}
	// A cloud in another country is nothing new, a small operator is.
	b.now = b.now.Add(24 * time.Hour)
	ops := filepath.Join(b.dir, "ops2")
	os.WriteFile(ops, []byte("198.18.8.0\t198.18.8.255\t64500\tRU\tEXAMPLE-CAM Beispiel Kameradienst GmbH\n198.18.10.0\t198.18.10.255\t8075\tBR\tMS - Microsoft\n"), 0o600) //nolint:errcheck
	b.ops = operators.Open(ops)
	b.apply(b.report(web(0, "198.18.8.0/24", 5), web(0, "198.18.10.0/24", 5)))
	if e = b.events(RuleNewDest); len(e) != 3 || len(e[0].Data.Items) != 1 || !e[0].Data.Items[0].Known || e[0].Data.Items[0].Country != "RU" {
		t.Errorf("%+v", e[0])
	}
}

func TestNamesMissing(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	b.apply(b.report(web(0, "198.18.3.0/24", 10)))             // Netflix is known by its network
	b.st.DB().Exec(`UPDATE contacts SET operator = 'Hetzner'`) //nolint:errcheck
	b.apply(b.report(web(0, "198.18.12.0/24", 10)))
	if e := b.events(RuleNewDest); len(e) != 0 {
		t.Errorf("an operator already behind a known service: %+v", e)
	}
	b.apply(b.report(web(0, "198.18.12.0/24", 10, "new.vendor.example"), web(0, "198.18.8.0/24", 10)))
	if e := b.events(RuleNewDest); len(e) != 1 || len(e[0].Data.Items) != 1 {
		t.Errorf("%+v", e)
	}
}

func TestForeignDNS(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	doh := web(0, "8.8.8.0/24", 100)
	port := wire.Row{Dev: 0, Net: "198.18.12.0/24", Class: "dns", Up: 10, Down: 10, Conns: 1}
	b.apply(b.report(doh))
	b.apply(b.report(doh))
	b.apply(b.report(port, web(1, "8.8.8.0/24", 100)))
	e := b.events(RuleForeignDNS)
	if len(e) != 1 || len(e[0].Data.Items) != 2 || e[0].Data.Items[0].Up != 200 || e[0].Data.Items[0].Dest != "Google DNS" || e[0].Data.Items[1].Dest != "DNS bei Hetzner" {
		t.Fatalf("%+v", e)
	}
	ctx := context.Background()
	if err := b.Settle(ctx, e[0].ID, true); err != nil {
		t.Fatal(err)
	}
	b.apply(b.report(doh, port))
	if len(b.events(RuleForeignDNS)) != 1 {
		t.Error("it was said to be in order")
	}
	b.apply(b.report(web(0, "9.9.9.0/24", 1)))
	if len(b.events(RuleForeignDNS)) != 2 {
		t.Error("another server is something new")
	}
	b.Settle(ctx, b.events(RuleForeignDNS)[0].ID, true)  //nolint:errcheck
	b.Settle(ctx, b.events(RuleForeignDNS)[1].ID, false) //nolint:errcheck
	b.apply(b.report(doh))
	if e = b.events(RuleForeignDNS); e[len(e)-1].State != "open" || b.one(`SELECT count(*) FROM allowed`) != 1 {
		t.Errorf("taken back: %+v", e)
	}
	if b.Settle(ctx, 12345, true) == nil {
		t.Error("an event that does not exist")
	}
}

func dnsRow(net, class string, up, down uint64) wire.Row {
	return wire.Row{Dev: 0, Net: net, Class: class, Up: up, Down: down, Conns: 1}
}

func TestForeignDNSIsJudgedByTheProtocol(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	b.apply(b.report(dnsRow("8.8.8.0/24", "icmp", 50, 50)))
	if e := b.events(RuleForeignDNS); len(e) != 0 {
		t.Fatalf("a ping is no question: %+v", e)
	}
	// In one report with pings the questions are still found, whatever comes first, each protocol with its own amount.
	b.apply(b.report(dnsRow("8.8.8.0/24", "icmp", 50, 50), dnsRow("8.8.8.0/24", "dns", 7, 9), dnsRow("8.8.8.0/24", "dot", 8, 9), web(0, "8.8.8.0/24", 9)))
	e := b.events(RuleForeignDNS)
	if len(e) != 1 || len(e[0].Data.Items) != 3 {
		t.Fatalf("%+v", e)
	}
	for i, want := range []Item{{Class: "dns", Up: 7}, {Class: "dot", Up: 8}, {Class: "web", Up: 9}} {
		if x := e[0].Data.Items[i]; x.Class != want.Class || x.Up != want.Up || x.Silent || x.Dest != "Google DNS" {
			t.Errorf("%+v", x)
		}
	}
}

func TestForeignDNSWithoutAnswer(t *testing.T) {
	ctx := context.Background()
	b := learned(t, Options{LearningDays: 28})
	b.ruleSet.Notify[RuleForeignDNS] = true
	b.now = b.now.AddDate(0, 0, 60) // learning is over
	sent := func() int64 {
		return b.one(`SELECT count(*) FROM events WHERE rule = 'foreign_dns' AND message = 'sent'`)
	}
	asked := dnsRow("198.18.12.0/24", "dns", 10, 0)
	b.apply(b.report(asked))
	b.apply(b.report(asked))
	e := b.events(RuleForeignDNS)
	if len(e) != 1 || len(e[0].Data.Items) != 1 || !e[0].Data.Items[0].Silent || e[0].Data.Items[0].Up != 20 || sent() != 0 {
		t.Fatalf("listed as unanswered, without a message: %+v", e)
	}
	// In order is only that nobody answers. An answer makes it a new finding, with a message.
	if err := b.Settle(ctx, e[0].ID, true); err != nil {
		t.Fatal(err)
	}
	b.apply(b.report(asked))
	if len(b.events(RuleForeignDNS)) != 1 {
		t.Error("it was said to be in order")
	}
	b.apply(b.report(dnsRow("198.18.12.0/24", "dns", 10, 30)))
	if n := b.one(`SELECT count(*) FROM events WHERE rule = 'foreign_dns' AND state = 'open'`); n != 1 || sent() != 1 {
		t.Error("it answers now:", n, sent())
	}
	// The same within an open finding: the answer may come a report later.
	b.now = b.now.AddDate(0, 0, 2)
	b.exec(`DELETE FROM events`, `DELETE FROM allowed`)
	b.apply(b.report(asked))
	b.apply(b.report(dnsRow("198.18.12.0/24", "dns", 0, 30)))
	if e = b.events(RuleForeignDNS); len(e) != 1 || e[0].Data.Items[0].Silent || sent() != 1 {
		t.Errorf("%+v", e)
	}
	b.apply(b.report(asked))
	if e = b.events(RuleForeignDNS); e[0].Data.Items[0].Silent || sent() != 1 {
		t.Errorf("answered once is answered, and one message is enough: %+v", e)
	}
}

func TestOldForeignDNSFindingsAreLookedAtAgain(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	b.apply(b.report(dnsRow("198.18.12.0/24", "dns", 10, 0), web(0, "9.9.9.0/24", 5)))
	dev := b.info[tvMAC].ID
	b.exec(`DELETE FROM events`)
	put := func(state, items string) {
		if _, err := b.st.DB().Exec(`INSERT INTO events (rule, device, at, last, state, learning, message, data) VALUES ('foreign_dns', ?, 1, 1, ?, 0, '', ?)`, dev, state, `{"items":[`+items+`]}`); err != nil {
			t.Fatal(err)
		}
	}
	ping, dead, real := `{"dest":"Google DNS","class":"icmp","up":1}`, `{"dest":"DNS bei Hetzner","class":"dns","up":1}`, `{"dest":"Quad9 DNS","class":"web","up":1}`
	put("open", ping)
	put("ok", ping)
	put("open", ping+","+dead+","+real)
	for range 2 {
		b.open(filepath.Join(b.dir, "ops"), b.opt)
		var got []string
		rows, err := b.st.DB().Query(`SELECT state || data FROM events ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var x string
			rows.Scan(&x) //nolint:errcheck
			got = append(got, x)
		}
		rows.Close()
		if len(got) != 2 || !strings.HasPrefix(got[0], "ok") || strings.Contains(got[1], "icmp") || strings.Count(got[1], "silent") != 1 || !strings.Contains(got[1], `"up":1,"silent":true},{"dest":"Quad9`) {
			t.Fatalf("%q", got)
		}
	}
}

func TestMessagesAreFew(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	var devices []wire.Device
	for i := range 12 {
		devices = append(devices, wire.Device{MAC: fmt.Sprintf("00:00:5e:00:53:%02x", 0x50+i), Net: "media"})
	}
	r := b.report()
	r.Devices = devices
	b.apply(r)
	if b.one(`SELECT count(*) FROM messages`) != perDayAll || b.one(`SELECT count(*) FROM events WHERE message = 'held'`) != 12-perDayAll {
		t.Error("messages:", b.one(`SELECT count(*) FROM messages`))
	}
}

func TestRestart(t *testing.T) {
	b := learned(t, Options{LearningDays: 28})
	until := b.learning
	b.open(filepath.Join(b.dir, "ops"), b.opt)
	if s, l := b.Status(); l != until || s.At == 0 || b.info[tvMAC].Kind != "tv" {
		t.Error("the state does not survive a restart")
	}
	b.apply(b.report(web(0, "198.18.3.0/24", 1, "a.netflix.com")))
}

// fillYear writes what is left after a year: every table filled for the time it is kept.
func fillYear(b *bench, devices int) {
	b.t.Helper()
	tx, err := b.st.DB().Begin()
	if err != nil {
		b.t.Fatal(err)
	}
	must := func(q string, args ...any) {
		if _, err := tx.Exec(q, args...); err != nil {
			b.t.Fatal(err)
		}
	}
	for d := range devices {
		must(`INSERT INTO devices (mac, net, first_seen, last_seen) VALUES (?, 'media', 1, 2)`, fmt.Sprintf("00:00:5e:00:53:%02x", d))
	}
	for d := range 60 {
		must(`INSERT INTO dests (key, kind, name) VALUES (?, 'service', ?)`, fmt.Sprintf("d%d", d), fmt.Sprintf("Ein Dienst mit Namen %d", d))
	}
	for n := range devices * 45 {
		must(`INSERT INTO hostnames (name) VALUES (?)`, fmt.Sprintf("edge-%d.region-eu-central.service.vendor.example", n))
	}
	fill := func(table string, slots, first int64, dests int) {
		stmt, err := tx.Prepare(`INSERT INTO ` + table + ` VALUES (?,?,?,?,?,?)`)
		if err != nil {
			b.t.Fatal(err)
		}
		defer stmt.Close()
		for s := first; s < first+slots; s++ {
			for d := range devices {
				for k := range dests {
					if _, err := stmt.Exec(s, d+1, 2+(d+k*3)%60, 1000000+s%7919*977, 40000000+s%104729*7919, 3+s%40); err != nil {
						b.t.Fatal(err)
					}
				}
			}
		}
	}
	now := b.now.Unix()
	fill("sums5", 7*288, now/300-7*288+1, 4)
	fill("sums60", 90*24, now/3600-90*24+1, 6)
	fill("sumsday", 365, now/86400-364, 15)
	for s := now/86400 - 29; s <= now/86400; s++ {
		for d := range devices {
			for n := range 45 {
				must(`INSERT INTO hosts VALUES (?,?,?,?,?,?,?)`, s, d+1, 2+n%15, d*45+n+1, 1000000, 40000000, 12)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) size() float64 {
	n, err := b.st.Size(context.Background())
	if err != nil {
		b.t.Fatal(err)
	}
	return float64(n) / 1e6
}

func TestSizeOfAYear(t *testing.T) {
	b := setup(t, 200<<20, Options{})
	fillYear(b, 30)
	all := b.size()
	t.Logf("MEASURED 30 devices after a year: %.1f MB", all)
	for _, x := range []string{"sums5", "sums60", "sumsday", "hosts"} {
		rows := b.one(`SELECT count(*) FROM ` + x)
		before := b.size()
		b.st.DB().Exec(`DELETE FROM ` + x) //nolint:errcheck
		t.Logf("  %-8s %7d rows, %5.1f MB, %4.1f bytes a row", x, rows, before-b.size(), (before-b.size())*1e6/float64(rows))
	}
	if all > 35 {
		t.Error("larger than calculated")
	}
}

func TestUpperLimit(t *testing.T) {
	const max = 24 << 20 // the year above does not fit
	b := setup(t, max, Options{})
	b.apply(b.report())
	b.kind(tvMAC, "tv")
	// Fill the fine windows until SQLite refuses, as a mistake in our estimate would.
	full := false
	for s := int64(0); s < 90 && !full; s++ {
		tx, err := b.st.DB().Begin()
		if err != nil {
			t.Fatal(err)
		}
		for i := range int64(20000) {
			if _, err = tx.Exec(`INSERT INTO sums5 VALUES (?,?,?,1000000,40000000,9)`, b.now.Unix()/300-100*(90-s)+i/200, i%200+10, s); err != nil {
				break
			}
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			if full = store.Full(err); !full {
				t.Fatal(err)
			}
			tx.Rollback() //nolint:errcheck
		}
	}
	if !full {
		t.Fatal("the limit was not reached")
	}
	big := make([]wire.Row, 0, 3000)
	for i := range 3000 {
		big = append(big, web(0, netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 19, byte(i), 0}), 24).String(), 1, fmt.Sprintf("a-rather-long-name-%d.of.some.vendor.example", i)))
	}
	for range 20 {
		b.now = b.now.Add(5 * time.Minute)
		b.apply(b.report(big...))
	}
	info, err := os.Stat(filepath.Join(b.dir, "db"))
	if err != nil || info.Size() > max {
		t.Error(info.Size(), err)
	}
	if n := b.one(`SELECT sum(up) FROM sums5 s JOIN devices d ON d.id = s.device WHERE d.mac = ?`, tvMAC); n != 60000 {
		t.Error("new sums were lost:", n)
	}
	t.Logf("%.1f MB of %.1f MB in use", b.size(), float64(max)/1e6)
}

// TestWeeks plays the invented household through the real collector.
func TestWeeks(t *testing.T) {
	b := setup(t, 200<<20, Options{LearningDays: 28})
	end := b.now
	start := end.AddDate(0, 0, -40)
	h := sim.NewHouse(start, end, 7)
	p := sim.NewPlayer(h)
	chosen, n := false, 0
	var sentUp uint64
	check := func(r *wire.Report) {
		raw, _ := json.Marshal(r)
		if strings.Contains(string(raw), "person.example") || strings.Contains(string(raw), "icloud") {
			t.Fatal("a name a phone asked for has left the router")
		}
		for _, x := range r.Rows {
			sentUp += x.Up
		}
		if n++; !chosen {
			chosen = true
			for _, x := range b.Devices() {
				if name, kind := sim.Choice(x.MAC); name+kind != "" {
					if err := b.SetDevice(context.Background(), x.ID, name, kind); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		h.Full = n%2016 < 12 // an hour every week
	}
	apply := func(ctx context.Context, r *wire.Report) (map[string]string, error) {
		b.now = h.Now()
		if err := r.Check(); err != nil {
			return nil, err
		}
		return b.Apply(ctx, r)
	}
	at := time.Now()
	if err := p.Play(context.Background(), 5*time.Minute, apply, check); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d reports in %s, %.1f MB", n, time.Since(at).Round(time.Millisecond), b.size())
	if got := b.one(`SELECT sum(up) FROM sumsday`); uint64(got) != sentUp {
		t.Errorf("sent %d, stored %d", sentUp, got)
	}
	list, _ := b.Events(context.Background(), 0, 1000)
	count := map[string]int{}
	for _, e := range list {
		count[e.Rule]++
		t.Logf("%s %s %s learning=%t %q %+v", time.Unix(e.At, 0).Format("02.01. 15:04"), e.Rule, b.byID(e.Device).Title, e.Learning, e.Message, e.Data)
	}
	if count[RuleUpload] != 1 || count[RuleNewDevice] != 1 || count[RuleForeignDNS] != 1 || count[RuleNewDest] < 1 || count[RuleNewDest] > 3 {
		t.Error("findings:", count)
	}
	if b.one(`SELECT count(*) FROM messages`) != 2 {
		t.Error("messages:", b.one(`SELECT count(*) FROM messages`))
	}
	if b.one(`SELECT max(julianday('now')) FROM hosts WHERE slot <= ?`, b.st.Day(b.now)-30) != 0 {
		t.Error("host names older than 30 days")
	}
}

// What is kept is the same in every language; the words are chosen when somebody reads.
func TestMessageInBothLanguages(t *testing.T) {
	x := &Info{MAC: tvMAC, Title: lang.UnknownDevice("…53:01"), From: "mac"}
	for rule, f := range map[string]Finding{
		RuleNewDevice: {Net: "media"}, RuleUpload: {Up: 5e6, Usual: 1200000, Top: "Uhrzeit"},
		RuleForeignDNS: {Items: []Item{{Dest: lang.DNSAt("Example")}}}, RuleNewDest: {Items: []Item{{Dest: "Nicht aufgeschlüsselt"}, {Dest: "Netflix"}}},
	} {
		en, de := Message(lang.EN, x, rule, f, "https://x.example"), Message(lang.DE, x, rule, f, "https://x.example")
		for _, text := range []string{en.Title, en.Short, en.Text} {
			if text == "" || regexp.MustCompile(`[äöüß„]|Gerät|Uhrzeit|DNS bei|eine[mr]? `).MatchString(text) {
				t.Errorf("%s: %q", rule, text)
			}
		}
		if de.Title == en.Title || !strings.Contains(de.Text, "Unbekanntes Gerät") || !strings.Contains(en.Text, "Unknown device") {
			t.Errorf("%+v\n%+v", de, en)
		}
	}
	if m := Message(lang.EN, x, RuleUpload, Finding{Up: 5e6, Usual: 1200000, Top: "Uhrzeit"}, ""); !strings.HasPrefix(m.Text, "Unknown device …53:01: 5.0 MB in one hour, most of it to Time. Usually it is at most 1.2 MB an hour.") {
		t.Error(m.Text)
	}
}
