// Package sim plays an invented household: a table of connections, neighbours and DNS answers as the router's kernel
// would show them, for as many weeks as needed in a few seconds. Every address in it is from a range reserved for
// examples and benchmarks, every MAC address from the range for documentation.
package sim

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	mrand "math/rand/v2"
	"net/netip"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/hobbyquaker/phonehome/internal/ctnl"
	"github.com/hobbyquaker/phonehome/internal/feeder"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// Operators is an invented list for internal/operators. The numbers are real where a rule needs them.
const Operators = `198.18.1.0	198.18.1.255	16509	US	AMAZON-02 - Amazon.com, Inc.
198.18.2.0	198.18.2.255	16509	IE	AMAZON-02 - Amazon.com, Inc.
198.18.3.0	198.18.3.255	2906	US	AS-SSI - Netflix Streaming Services Inc.
198.18.4.0	198.18.4.255	15169	US	GOOGLE - Google LLC
198.18.5.0	198.18.5.255	396982	US	GOOGLE-CLOUD-PLATFORM - Google LLC
198.18.6.0	198.18.6.255	20940	NL	AKAMAI-ASN1 Akamai International B.V.
198.18.7.0	198.18.7.255	13335	US	CLOUDFLARENET - Cloudflare, Inc.
198.18.8.0	198.18.8.255	64500	DE	EXAMPLE-CAM Example Camera Service Ltd
198.18.9.0	198.18.9.255	64501	CN	EXAMPLE-CAM-CN Example Camera Service Asia
198.18.10.0	198.18.10.255	8075	US	MICROSOFT-CORP-MSN-AS-BLOCK - Microsoft Corporation
198.18.11.0	198.18.11.255	714	US	APPLE-ENGINEERING - Apple Inc.
198.18.12.0	198.18.12.255	24940	DE	HETZNER-AS Hetzner Online GmbH
8.8.8.0	8.8.8.255	15169	US	GOOGLE - Google LLC
2001:2::	2001:2:0:ffff:ffff:ffff:ffff:ffff	15169	US	GOOGLE - Google LLC
`

// Rhythms: how active something is over a day, hour by hour.
const (
	always  = "555555555555555555555555"
	evening = "100000011112211112369993"
	day     = "110000147666666666777532"
	voice   = "111111379644443344668742"
	morning = "000000005985200000000000"
)

// habit is a connection a device keeps opening.
type habit struct {
	to      string // address
	port    uint16
	udp     bool
	host    string  // asked for before; empty: no question was seen
	up      float64 // bytes per day
	down    float64
	rhythm  string
	long    bool // one connection for days
	weekend float64
	from    int // days before the end when it begins; 0: always there
	until   int
}

type device struct {
	mac    string
	net    string
	ip     string
	ip6    string
	lease  string
	kind   string // chosen on the page of the demo
	name   string
	habits []habit
	from   int
}

const mb, gb = 1e6, 1e9

func echo(mac byte, ip, name string, much float64) device {
	return device{mac: fmt.Sprintf("00:00:5e:00:53:%02x", mac), net: "media", ip: ip, lease: "amazon-" + fmt.Sprintf("%02x", mac), kind: "speaker", name: name, habits: []habit{
		{to: "198.18.1.10", port: 443, host: "avs-alexa-eu.amazon.com", up: 34 * mb * much, down: 90 * mb * much, rhythm: voice, long: true},
		{to: "198.18.2.11", port: 443, host: "device-metrics-eu.amazon.com", up: 6 * mb * much, down: 1 * mb, rhythm: always},
		{to: "198.18.1.12", port: 443, up: 5 * mb * much, down: 14 * mb, rhythm: voice},
		{to: "198.18.5.13", port: 443, host: "audio4-ak-spotify-com.akamaized.net", up: 1.4 * mb * much, down: 130 * mb * much, rhythm: day},
		{to: "198.18.12.4", port: 123, udp: true, up: 4000, down: 4000, rhythm: always},
	}}
}

// English gives the household English names. The tests know the German ones.
var English bool

var english = map[string]string{
	"Echo Küche": "Echo kitchen", "Echo Wohnzimmer": "Echo living room", "Echo Bad": "Echo bathroom", "Fernseher Wohnzimmer": "TV living room",
	"Kamera-Zentrale": "Camera hub", "Waschmaschine": "Washing machine", "Geschirrspüler": "Dishwasher", "Drucker": "Printer", "Spielkonsole Kinderzimmer": "Console kids' room",
	"tv-schlafzimmer-mit-einem-wirklich-sehr-langen-namen-vom-hersteller": "tv-bedroom-with-a-really-very-long-name-from-the-manufacturer",
}

func household() []device {
	all := germans()
	for i := range all {
		if English {
			all[i].name = cmp.Or(english[all[i].name], all[i].name)
			all[i].lease = cmp.Or(english[all[i].lease], all[i].lease)
		}
	}
	return all
}

func germans() []device {
	return []device{
		echo(0x01, "10.0.2.101", "Echo Küche", 1.7), echo(0x02, "10.0.2.102", "Echo Wohnzimmer", 1.4), echo(0x03, "10.0.2.103", "Echo Bad", .5), echo(0x04, "10.0.2.104", "", .8),
		{mac: "00:00:5e:00:53:10", net: "media", ip: "10.0.2.110", ip6: "2001:db8:2::110", lease: "lgwebostv", kind: "tv", name: "Fernseher Wohnzimmer", habits: []habit{
			{to: "198.18.3.20", port: 443, host: "ipv4-c001-fra001-ix.1.oca.nflxvideo.net", up: 34 * mb, down: 3.4 * gb, rhythm: evening, weekend: 1.8},
			{to: "198.18.2.21", port: 443, host: "api-global.netflix.com", up: 5 * mb, down: 9 * mb, rhythm: evening, weekend: 1.6},
			{to: "198.18.4.22", port: 443, udp: true, host: "rr3---sn-4g5e6nzl.googlevideo.com", up: 27 * mb, down: 2.1 * gb, rhythm: evening, weekend: 1.5},
			{to: "198.18.2.23", port: 443, host: "eic.lgtvcommon.com", up: 13 * mb, down: 6 * mb, rhythm: always},
			{to: "198.18.2.24", port: 443, host: "eu.ibs.lgappstv.com", up: 8 * mb, down: 7 * mb, rhythm: evening},
			{to: "198.18.6.25", port: 443, host: "ard-mcdn.de", up: 3 * mb, down: 400 * mb, rhythm: evening},
			{to: "198.18.1.26", port: 443, host: "d1a2b3c4.cloudfront.net", up: 3 * mb, down: 40 * mb, rhythm: evening},
			{to: "8.8.8.8", port: 53, udp: true, up: 60000, down: 140000, rhythm: evening},
			{to: "2001:2:0::22", port: 443, udp: true, host: "i.ytimg.com", up: 1 * mb, down: 60 * mb, rhythm: evening},
		}},
		{mac: "00:00:5e:00:53:11", net: "media", ip: "10.0.2.111", lease: "tv-schlafzimmer-mit-einem-wirklich-sehr-langen-namen-vom-hersteller", kind: "tv", habits: []habit{
			{to: "198.18.2.31", port: 443, host: "eic.lgtvcommon.com", up: 11 * mb, down: 4 * mb, rhythm: always},
			{to: "198.18.4.32", port: 443, udp: true, host: "rr1---sn-4g5ednsz.googlevideo.com", up: 6 * mb, down: 500 * mb, rhythm: evening},
			{to: "198.18.7.33", port: 443, host: "static.disneyplus.com", up: 2 * mb, down: 300 * mb, rhythm: evening, weekend: 3},
		}},
		{mac: "00:00:5e:00:53:12", net: "media", ip: "10.0.2.112", lease: "soundbar", kind: "speaker", name: "Soundbar", habits: []habit{
			{to: "198.18.5.41", port: 443, host: "ap-gew4.spotify.com", up: 8 * mb, down: 350 * mb, rhythm: day, long: true},
			{to: "198.18.1.42", port: 443, up: 4 * mb, down: 3 * mb, rhythm: always},
		}},
		{mac: "00:00:5e:00:53:13", net: "media", ip: "10.0.2.113", lease: "hub", kind: "camera", name: "Kamera-Zentrale", habits: []habit{
			{to: "198.18.8.51", port: 8883, host: "mqtt.cam.example", up: 7 * mb, down: 2 * mb, rhythm: always, long: true},
			{to: "198.18.1.52", port: 443, up: 32 * mb, down: 6 * mb, rhythm: day},
			{to: "198.18.9.53", port: 443, host: "ota.cam.example", up: 1 * mb, down: 3 * mb, rhythm: always, from: 9},
			{to: "198.18.13.54", port: 32100, udp: true, up: 700000, down: 300000, rhythm: always},
		}},
		{mac: "00:00:5e:00:53:14", net: "media", ip: "10.0.2.114", lease: "washer", kind: "appliance", name: "Waschmaschine", habits: []habit{
			{to: "198.18.2.61", port: 443, host: "prod.home-connect.com", up: 6 * mb, down: 3 * mb, rhythm: day, long: true},
			{to: "198.18.10.62", port: 443, host: "telemetry.vendor.example", up: 4000, down: 9000, rhythm: morning, from: 12, until: 11},
		}},
		{mac: "00:00:5e:00:53:15", net: "media", ip: "10.0.2.115", lease: "dishwasher", kind: "appliance", name: "Geschirrspüler", habits: []habit{
			{to: "198.18.2.63", port: 443, host: "prod.home-connect.com", up: 7 * mb, down: 2 * mb, rhythm: day, long: true}}},
		{mac: "00:00:5e:00:53:16", net: "media", ip: "10.0.2.116", lease: "printer", kind: "thing", name: "Drucker", habits: []habit{
			{to: "198.18.1.71", port: 443, host: "www.hpsmart.com", up: 2 * mb, down: 1 * mb, rhythm: day}}},
		{mac: "00:00:5e:00:53:17", net: "media", ip: "10.0.2.117", lease: "espressif", from: 5, habits: []habit{
			{to: "198.18.12.81", port: 1883, host: "broker.iot.example", up: 2 * mb, down: 1 * mb, rhythm: always, long: true}}},
		{mac: "00:00:5e:00:53:18", net: "media", ip: "10.0.2.118", lease: "steamdeck", kind: "console", name: "Steam Deck", habits: []habit{
			{to: "198.18.7.101", port: 443, host: "cache1-fra1.steamcontent.com", up: 22 * mb, down: 1.9 * gb, rhythm: evening, weekend: 2.2},
			{to: "198.18.7.102", port: 443, host: "api.steampowered.com", up: 14 * mb, down: 60 * mb, rhythm: evening, weekend: 1.8},
			{to: "198.18.1.103", port: 443, up: 5 * mb, down: 30 * mb, rhythm: evening}}},
		{mac: "00:00:5e:00:53:19", net: "media", ip: "10.0.2.119", lease: "console-2", kind: "console", name: "Spielkonsole Kinderzimmer", habits: []habit{
			{to: "198.18.4.111", port: 443, udp: true, host: "rr5---sn-4g5e6nzl.googlevideo.com", up: 9 * mb, down: 700 * mb, rhythm: evening, weekend: 1.9},
			{to: "198.18.10.112", port: 443, up: 31 * mb, down: 480 * mb, rhythm: evening, weekend: 2},
			{to: "198.18.7.113", port: 443, host: "video-edge.fra02.ttvnw.net", up: 4 * mb, down: 260 * mb, rhythm: evening}}},
		{mac: "00:00:5e:00:53:1a", net: "media", ip: "10.0.2.120", lease: "appletv", kind: "player", name: "Apple TV", habits: []habit{
			{to: "198.18.11.121", port: 443, host: "play.itunes.apple.com", up: 12 * mb, down: 420 * mb, rhythm: evening, weekend: 1.6},
			{to: "198.18.3.122", port: 443, host: "ipv4-c002-fra001-ix.1.oca.nflxvideo.net", up: 11 * mb, down: 900 * mb, rhythm: evening, weekend: 1.7}}},
		// Devices of people and servers: only totals.
		{mac: "02:00:5e:00:53:20", net: "lan", ip: "10.0.1.20", lease: "phone-a", habits: []habit{
			{to: "198.18.11.91", port: 443, host: "gateway.icloud.com", up: 700 * mb, down: 3 * gb, rhythm: day},
			{to: "198.18.4.92", port: 443, host: "secret.person.example", up: 90 * mb, down: 2 * gb, rhythm: evening}}},
		{mac: "06:00:5e:00:53:21", net: "lan", ip: "10.0.1.21", lease: "phone-b", habits: []habit{{to: "198.18.11.93", port: 443, up: 400 * mb, down: 4 * gb, rhythm: day}}},
		{mac: "0a:00:5e:00:53:22", net: "lan", ip: "10.0.1.22", habits: []habit{{to: "198.18.7.94", port: 443, up: 150 * mb, down: 2 * gb, rhythm: evening}}},
		{mac: "00:00:5e:00:53:23", net: "lan", ip: "10.0.1.23", lease: "laptop", kind: "computer", habits: []habit{{to: "198.18.10.95", port: 443, up: 1.7 * gb, down: 14 * gb, rhythm: day}}},
		{mac: "00:00:5e:00:53:24", net: "lan", ip: "10.0.1.24", lease: "backup", kind: "server", habits: []habit{{to: "198.18.10.96", port: 443, up: 1.1 * gb, down: 200 * mb, rhythm: "990000000000000000000000"}}},
		{mac: "00:00:5e:00:53:25", net: "lan", ip: "10.0.1.25", lease: "containers", kind: "server", habits: []habit{{to: "198.18.6.97", port: 443, up: 300 * mb, down: 9 * gb, rhythm: always}}},
	}
}

type live struct {
	flow ctnl.Flow
	ends time.Time
}

// House is the household as a source for the feeder.
type House struct {
	devices []device
	now     time.Time
	end     time.Time
	rnd     *mrand.Rand
	open    map[[2]int]*live
	ended   []ctnl.Flow
	id      uint32
	port    uint16
	// Answer receives DNS answers, as IP packets.
	Answer func([]byte)
	// Full pretends a scan has filled the table.
	Full bool
}

// Networks of the house, as they stand in the feeder's configuration.
var Networks = []feeder.Network{{Interface: "eth0.2", Name: "media", Limit: wire.Services}, {Interface: "eth0", Name: "lan", Limit: wire.Services}}

// NewHouse starts at a time; end is what the days of habits count back from.
func NewHouse(start, end time.Time, seed uint64) *House {
	return &House{devices: household(), now: start, end: end, rnd: mrand.New(mrand.NewPCG(seed, 1)), open: map[[2]int]*live{}, Answer: func([]byte) {}}
}

// Now is the time in the house.
func (h *House) Now() time.Time { return h.now }

func (h *House) there(days int) bool {
	return days == 0 || !h.now.Before(h.end.AddDate(0, 0, -days))
}

// Step lets time pass.
func (h *House) Step(d time.Duration) {
	h.now = h.now.Add(d)
	h.ended = h.ended[:0]
	hour := h.now.Hour()
	weekend := h.now.Weekday() == time.Saturday || h.now.Weekday() == time.Sunday
	for i, dev := range h.devices {
		if !h.there(dev.from) {
			continue
		}
		for j, b := range dev.habits {
			k := [2]int{i, j}
			l := h.open[k]
			if l != nil && !l.ends.After(h.now) {
				h.ended = append(h.ended, l.flow)
				delete(h.open, k)
				l = nil
			}
			if !h.there(b.from) || b.until != 0 && h.there(b.until) {
				continue
			}
			sum := 0.0
			for _, c := range b.rhythm {
				sum += float64(c - '0')
			}
			share := float64(b.rhythm[hour]-'0') / sum * d.Hours()
			if weekend && b.weekend > 0 {
				share *= b.weekend
			}
			share *= math.Exp(h.rnd.NormFloat64()*.35 - .06)
			up, down := b.up*share, b.down*share
			// The night in which the camera sent far too much.
			if dev.mac == "00:00:5e:00:53:13" && j == 1 && h.end.Sub(h.now) > 20*time.Hour && h.end.Sub(h.now) <= 20*time.Hour+48*time.Minute {
				up += 2.1 * gb * d.Minutes() / 48
			}
			if up < 40 {
				continue
			}
			if l == nil {
				l = h.connect(dev, b)
				h.open[k] = l
			}
			l.flow.OrigBytes += uint64(up)
			l.flow.ReplyBytes += uint64(down)
		}
	}
}

func (h *House) connect(dev device, b habit) *live {
	src, dst := netip.MustParseAddr(dev.ip), netip.MustParseAddr(b.to)
	if dst.Is6() {
		src = netip.MustParseAddr(dev.ip6)
	}
	if b.host != "" {
		h.Answer(Packet(netip.MustParseAddr(dev.ip), b.host, 300, dst))
	}
	h.id++
	h.port = max(1024, h.port+1)
	f := ctnl.Flow{ID: h.id, Proto: 6, OrigSrc: src, OrigDst: dst, ReplySrc: dst, SrcPort: h.port, DstPort: b.port, Counted: true}
	if b.udp {
		f.Proto = 17
	}
	stay := time.Duration(1+h.rnd.IntN(20)) * time.Minute
	if b.long {
		stay = time.Duration(20+h.rnd.IntN(60)) * time.Hour
	}
	return &live{f, h.now.Add(stay)}
}

// Ended returns the connections that ended in the last step.
func (h *House) Ended() []ctnl.Flow { return h.ended }

// Accounting implements ctnl.Source.
func (h *House) Accounting() (bool, error) { return true, nil }

// Count implements ctnl.Source.
func (h *House) Count() (int, error) {
	if h.Full {
		return 65536, nil
	}
	return len(h.open), nil
}

// Dump implements ctnl.Source.
func (h *House) Dump(f func(*ctnl.Flow) bool) error {
	for _, l := range h.open {
		x := l.flow
		if !f(&x) {
			return nil
		}
	}
	return nil
}

// Neighbours implements ctnl.Source.
func (h *House) Neighbours() ([]ctnl.Neighbour, error) {
	var out []ctnl.Neighbour
	for _, d := range h.devices {
		n := ctnl.Neighbour{Interface: map[string]string{"media": "eth0.2", "lan": "eth0"}[d.net], Addr: netip.MustParseAddr(d.ip)}
		var a, b, c, e, f, g byte
		fmt.Sscanf(d.mac, "%02x:%02x:%02x:%02x:%02x:%02x", &a, &b, &c, &e, &f, &g) //nolint:errcheck // written above
		n.MAC = [6]byte{a, b, c, e, f, g}
		out = append(out, n)
		if d.ip6 != "" {
			n.Addr = netip.MustParseAddr(d.ip6)
			out = append(out, n)
		}
	}
	return out, nil
}

// Addresses implements ctnl.Source.
func (h *House) Addresses() ([]ctnl.Address, error) {
	return []ctnl.Address{{Interface: "eth0.2", Prefix: netip.MustParsePrefix("10.0.2.1/24")}, {Interface: "eth0.2", Prefix: netip.MustParsePrefix("2001:db8:2::1/64")},
		{Interface: "eth0", Prefix: netip.MustParsePrefix("10.0.1.1/24")}, {Interface: "eth1", Prefix: netip.MustParsePrefix("192.0.2.1/24")}}, nil
}

// Lease is the name a device gave to the DHCP server.
func (h *House) Lease(mac string) string {
	for _, d := range h.devices {
		if d.mac == mac {
			return d.lease
		}
	}
	return ""
}

// Choice returns the name and kind that somebody chose for a device on the page.
func Choice(mac string) (name, kind string) {
	for _, d := range household() {
		if d.mac == mac {
			return d.name, d.kind
		}
	}
	return "", ""
}

// Packet builds an IPv4 packet with a DNS answer.
func Packet(client netip.Addr, host string, ttl uint32, addrs ...netip.Addr) []byte {
	name := dnsmessage.MustNewName(host + ".")
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	for _, a := range addrs {
		rh := dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: ttl}
		if a.Is4() {
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: rh, Body: &dnsmessage.AResource{A: a.As4()}})
		} else {
			m.Questions[0].Type = dnsmessage.TypeAAAA
			m.Answers = append(m.Answers, dnsmessage.Resource{Header: rh, Body: &dnsmessage.AAAAResource{AAAA: a.As16()}})
		}
	}
	body, err := m.Pack()
	if err != nil {
		panic(err)
	}
	to := client.As4()
	p := append([]byte{0x45, 0, 0, 0, 0, 0, 0, 0, 64, 17, 0, 0, 10, 0, 2, 1}, to[:]...)
	return append(append(p, 0, 53, 0xc0, 0, 0, 0, 0, 0), body...)
}

// Apply is where reports go.
type Apply func(ctx context.Context, r *wire.Report) (map[string]string, error)

// Player connects the house with a real collector.
type Player struct {
	House     *House
	Collector *feeder.Collector
	run       string
	seq       uint64
}

// NewPlayer returns a player.
func NewPlayer(h *House) *Player {
	id := make([]byte, 16)
	rand.Read(id) //nolint:errcheck // never fails
	c := feeder.NewCollector(h, Networks, feeder.DefaultLimits)
	c.SetClock(h.Now)
	c.SetModes(true, true)
	h.Answer = c.Packet
	return &Player{House: h, Collector: c, run: hex.EncodeToString(id)}
}

// Step lets time pass and returns the report about it.
func (p *Player) Step(d time.Duration) (*wire.Report, error) {
	p.House.Step(d)
	p.Collector.Ended(p.House.Ended())
	if err := p.Collector.Round(); err != nil {
		return nil, err
	}
	r := p.Collector.Take(p.House.Lease)
	p.seq++
	r.Run, r.Seq, r.To, r.Status.Version = p.run, p.seq, p.House.now.Unix(), "demo"
	r.From = r.To - int64(d.Seconds())
	return r, nil
}

// Reply takes over what the server said.
func (p *Player) Reply(levels map[string]string) {
	out := map[feeder.MAC]wire.Level{}
	for s, l := range levels {
		var m feeder.MAC
		if _, err := fmt.Sscanf(s, "%02x:%02x:%02x:%02x:%02x:%02x", &m[0], &m[1], &m[2], &m[3], &m[4], &m[5]); err == nil {
			out[m], _ = wire.ParseLevel(l)
		}
	}
	p.Collector.SetLevels(out)
}

// Play runs until the end of the house's time. after is called behind every report.
func (p *Player) Play(ctx context.Context, step time.Duration, apply Apply, after func(*wire.Report)) error {
	for p.House.now.Before(p.House.end) {
		r, err := p.Step(step)
		if err != nil {
			return err
		}
		levels, err := apply(ctx, r)
		if err != nil {
			return err
		}
		p.Reply(levels)
		if after != nil {
			after(r)
		}
	}
	return nil
}
