// Package feeder is the part that runs on the router: it adds up, in memory, how much each device has sent and received
// since the last report, and sends the sums. It writes nothing to a disk and changes nothing on the system.
package feeder

import (
	"encoding/hex"
	"errors"
	"fmt"
	"hash/maphash"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hobbyquaker/phonehome/internal/ctnl"
	"github.com/hobbyquaker/phonehome/internal/dnsread"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// MAC is a hardware address.
type MAC [6]byte

func (m MAC) String() string {
	s := hex.EncodeToString(m[:])
	return s[:2] + ":" + s[2:4] + ":" + s[4:6] + ":" + s[6:8] + ":" + s[8:10] + ":" + s[10:]
}

// Network is an interface that is looked at.
type Network struct {
	Interface string
	Name      string
	Limit     wire.Level // nothing finer leaves the router for this network, whatever the server asks for
}

// Limits keep the program small whatever happens around it.
type Limits struct {
	Entries int           // a larger table is not read at all
	Time    time.Duration // a round that takes longer is cut off
	Sums    int           // rows of one report
}

// DefaultLimits are meant for a small router.
var DefaultLimits = Limits{Entries: 20000, Time: 2 * time.Second, Sums: wire.MaxRows - 500}

type conn struct {
	orig, reply uint64
	round       uint32
	host        uint32
	mac         MAC
}

type sumKey struct {
	mac   MAC
	net   uint8
	class uint8
	many  bool
	host  uint32
	dst   netip.Prefix
}

type sum struct {
	up, down uint64
	conns    uint32
}

type neighbour struct {
	mac  MAC
	net  uint8
	seen time.Time
}

type prefixOf struct {
	prefix netip.Prefix
	net    int // -1: an interface that is not looked at
}

var classNames = []string{"", wire.Web, wire.QUIC, wire.DNS, wire.DoT, wire.MQTT, wire.NTP, wire.Mail, wire.SSH, wire.Telnet, wire.Push, wire.ICMP, wire.Inbound, wire.Other}

func classIndex(name string) uint8 { return uint8(slices.Index(classNames, name)) }

// Class sorts by protocol and port of the destination.
func Class(proto uint8, port uint16) string {
	tcp, udp := proto == 6, proto == 17
	switch {
	case (tcp || udp) && port == 53:
		return wire.DNS
	case (tcp || udp) && port == 853:
		return wire.DoT
	case udp && port == 443:
		return wire.QUIC
	case tcp && (port == 443 || port == 80 || port == 8080 || port == 8443):
		return wire.Web
	case tcp && (port == 8883 || port == 1883):
		return wire.MQTT
	case udp && port == 123:
		return wire.NTP
	case tcp && (port == 25 || port == 465 || port == 587 || port == 993):
		return wire.Mail
	case tcp && port == 22:
		return wire.SSH
	case tcp && port == 23:
		return wire.Telnet
	case tcp && (port == 5223 || port == 5228):
		return wire.Push
	case proto == 1 || proto == 58:
		return wire.ICMP
	}
	return wire.Other
}

// Collector keeps what is needed between two rounds.
type Collector struct {
	src    ctnl.Source
	nets   []Network
	limits Limits
	now    func() time.Time // the clock of the wall
	mono   func() time.Time // for durations

	mu    sync.Mutex
	seed  maphash.Seed
	based bool // there was a complete round to compare with
	round uint32
	conns map[uint64]conn
	sums  map[sumKey]sum
	neigh map[netip.Addr]neighbour
	pfx   []prefixOf
	own   map[netip.Addr]bool

	haveLevels bool
	levels     map[MAC]wire.Level

	names    map[nameKey]nameEntry
	textID   map[string]uint32
	text     map[uint32]string
	lastText uint32
	answer   dnsread.Answer

	present map[MAC]uint8 // devices seen since the last report
	st      wire.Status
}

// NewCollector returns an empty one.
func NewCollector(src ctnl.Source, nets []Network, limits Limits) *Collector {
	return &Collector{src: src, nets: nets, limits: limits, now: time.Now, mono: time.Now, seed: maphash.MakeSeed(), conns: map[uint64]conn{},
		sums: map[sumKey]sum{}, neigh: map[netip.Addr]neighbour{}, levels: map[MAC]wire.Level{}, names: map[nameKey]nameEntry{},
		textID: map[string]uint32{}, text: map[uint32]string{}, present: map[MAC]uint8{}}
}

// SetClock replaces the clock, for simulations.
func (c *Collector) SetClock(now func() time.Time) { c.now = now }

func (c *Collector) level(mac MAC, net uint8) wire.Level {
	return c.levels[mac].Cap(c.nets[net].Limit) // not in the list: Totals
}

// SetLevels takes over what the server says about devices and returns those that may no longer be looked at closely.
func (c *Collector) SetLevels(levels map[MAC]wire.Level) (reduced []MAC) {
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.levels
	c.levels, c.haveLevels = levels, true
	for mac, was := range old {
		if is := levels[mac]; is != was && was != wire.Off && is != wire.Services {
			c.forgetDevice(mac, is == wire.Off)
			reduced = append(reduced, mac)
		}
	}
	for mac, is := range levels {
		if _, known := old[mac]; !known && is == wire.Off {
			c.forgetDevice(mac, true)
			reduced = append(reduced, mac)
		}
	}
	return reduced
}

// local: inside the house, or nothing that leaves it.
func (c *Collector) local(a netip.Addr) bool {
	if a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return true
	}
	for i := range c.pfx {
		if c.pfx[i].prefix.Contains(a) {
			return true
		}
	}
	return false
}

func (c *Collector) netOf(a netip.Addr) int {
	for i := range c.pfx {
		if c.pfx[i].net >= 0 && c.pfx[i].prefix.Contains(a) && !c.own[a] {
			return c.pfx[i].net
		}
	}
	return -1
}

const (
	neighbourAge  = 24 * time.Hour // a privacy address may come back
	maxNeighbours = 8192
)

// surroundings reads which address belongs to which device. The kernel forgets quiet neighbours, we keep them a while.
func (c *Collector) surroundings(now time.Time) error {
	addrs, err := c.src.Addresses()
	if err != nil {
		return fmt.Errorf("addresses: %w", err)
	}
	list, err := c.src.Neighbours()
	if err != nil {
		return fmt.Errorf("neighbours: %w", err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	index := map[string]int{}
	for i, n := range c.nets {
		index[n.Interface] = i
	}
	c.pfx, c.own = c.pfx[:0], map[netip.Addr]bool{}
	for _, a := range addrs {
		net := -1
		if i, ok := index[a.Interface]; ok {
			net = i
		}
		c.own[a.Prefix.Addr()] = true
		// A link-local network is on every interface and says nothing.
		if !a.Prefix.Addr().IsLinkLocalUnicast() {
			c.pfx = append(c.pfx, prefixOf{a.Prefix.Masked(), net})
		}
	}
	for a, n := range c.neigh {
		if now.Sub(n.seen) > neighbourAge || now.Before(n.seen) {
			delete(c.neigh, a)
		}
	}
	for _, n := range list {
		i, ok := index[n.Interface]
		if !ok || n.MAC == (MAC{}) || n.MAC[0]&1 != 0 {
			continue
		}
		if _, known := c.neigh[n.Addr]; !known && len(c.neigh) >= maxNeighbours {
			continue
		}
		c.neigh[n.Addr] = neighbour{n.MAC, uint8(i), now}
	}
	return nil
}

var errLimit = errors.New("limit")

// Round reads the table once and adds up what is new. An error leaves the state as it was: the next round continues.
func (c *Collector) Round() error {
	began, now := c.mono(), c.now()
	err := c.readRound(began, now)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.RoundMS = int(c.mono().Sub(began).Milliseconds())
	if err != nil {
		c.st.Failed++
		c.st.Error = err.Error()
		if len(c.st.Error) > 300 {
			c.st.Error = c.st.Error[:300]
		}
	}
	return err
}

func (c *Collector) readRound(began, now time.Time) error {
	acct, err := c.src.Accounting()
	if err != nil {
		return fmt.Errorf("nf_conntrack_acct: %w", err)
	}
	count, err := c.src.Count()
	if err != nil {
		return fmt.Errorf("nf_conntrack_count: %w", err)
	}
	if err := c.surroundings(now); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.Acct, c.st.Entries, c.st.Error = acct, count, ""
	if count > c.limits.Entries {
		c.st.Skipped++
		return nil
	}
	c.round++
	read, uncounted, full, aborted := 0, 0, false, false
	err = c.src.Dump(func(f *ctnl.Flow) bool {
		if read++; read&255 == 0 && c.mono().Sub(began) > c.limits.Time || read > c.limits.Entries+c.limits.Entries/4 {
			aborted = true
			return false
		}
		if !f.Counted {
			if c.touch(f, now) {
				uncounted++
			}
			return true
		}
		if !c.flow(f, now, false) {
			full = true
			return false
		}
		return true
	})
	c.st.Uncounted = uncounted
	switch {
	case err != nil:
		return fmt.Errorf("connections: %w", err)
	case full:
		// Without its last counters a connection cannot be continued, and counting it as new would count it twice.
		c.conns, c.based = map[uint64]conn{}, false
		c.st.Restarts++
		return nil
	case aborted:
		c.st.Aborted++
		return nil // what was not reached keeps its counters
	}
	// An end message may still be on its way, so a connection is forgotten one round later.
	for k, x := range c.conns {
		if c.round-x.round >= 2 {
			delete(c.conns, k)
		}
	}
	c.based = true
	c.forgetNames(now)
	return nil
}

// Ended takes connections that the kernel has just forgotten, with their last counters.
func (c *Collector) Ended(list []ctnl.Flow) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.based {
		return
	}
	now := c.now()
	for i := range list {
		if list[i].Counted {
			c.flow(&list[i], now, true)
		}
	}
}

// LostEnds notes that end messages were dropped. The next round brings most of it.
func (c *Collector) LostEnds() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.LostEvents++
}

// LostNames notes DNS answers that were dropped.
func (c *Collector) LostNames(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.LostNames += n
}

// SetModes tells the report which of the optional parts run.
func (c *Collector) SetModes(events, names bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.Events, c.st.Names = events, names
}

// side finds the device of a connection that leaves or enters the house.
func (c *Collector) side(f *ctnl.Flow) (device, remote netip.Addr, net int, inbound, ok bool) {
	if net = c.netOf(f.OrigSrc); net >= 0 {
		// The answer's source is where it really went, also when the router rewrote the destination.
		if c.local(f.ReplySrc) {
			return
		}
		return f.OrigSrc, f.ReplySrc, net, false, true
	}
	if net = c.netOf(f.ReplySrc); net >= 0 && !c.local(f.OrigSrc) {
		return f.ReplySrc, f.OrigSrc, net, true, true
	}
	return
}

func (c *Collector) touch(f *ctnl.Flow, _ time.Time) bool {
	device, _, _, _, ok := c.side(f)
	if !ok {
		return false
	}
	if n, known := c.neigh[device]; known && c.level(n.mac, n.net) != wire.Off {
		c.present[n.mac] = n.net
	}
	return true
}

// flow adds what a connection has moved since it was last seen. False means the memory for connections is used up.
func (c *Collector) flow(f *ctnl.Flow, now time.Time, ended bool) bool {
	device, remote, net, inbound, ok := c.side(f)
	if !ok {
		return true
	}
	key := maphash.Comparable(c.seed, struct {
		id           uint32
		src, dst     netip.Addr
		sport, dport uint16
		proto        uint8
	}{f.ID, f.OrigSrc, f.OrigDst, f.SrcPort, f.DstPort, f.Proto})
	n, known := c.neigh[device]
	x, seen := c.conns[key]
	if !seen && !ended && len(c.conns) >= c.limits.Entries+c.limits.Entries/4 {
		return false
	}
	level := wire.Totals
	if known {
		level = c.level(n.mac, n.net)
	}
	if !seen {
		x.mac = n.mac
		if known && level == wire.Services && !inbound {
			x.host = c.nameOf(n.mac, remote, now)
		}
	}
	orig, reply := f.OrigBytes, f.ReplyBytes
	if orig >= x.orig && reply >= x.reply {
		orig, reply = orig-x.orig, reply-x.reply
	} // otherwise somebody set the counters back: what they show now is new
	if ended {
		delete(c.conns, key)
	} else {
		x.orig, x.reply, x.round = f.OrigBytes, f.ReplyBytes, c.round
		c.conns[key] = x
	}
	if known && level != wire.Off {
		c.present[n.mac] = n.net
	}
	if !c.based || orig|reply == 0 || level == wire.Off {
		return true // the first round only notes where the counters stand
	}
	up, down := orig, reply
	if inbound {
		up, down = reply, orig
	}
	if ended {
		c.st.LateUp, c.st.LateDown = c.st.LateUp+up, c.st.LateDown+down
	}
	if !known {
		c.st.UnknownUp, c.st.UnknownDown = c.st.UnknownUp+up, c.st.UnknownDown+down
		return true
	}
	k := sumKey{mac: n.mac, net: uint8(net)}
	if level == wire.Services {
		class := wire.Inbound
		if !inbound {
			class = Class(f.Proto, f.DstPort)
		}
		k.class, k.host = classIndex(class), x.host
		k.dst, _ = remote.Prefix(wire.Bits(remote))
	}
	s, ok := c.sums[k]
	if !ok && len(c.sums) >= c.limits.Sums && level == wire.Services {
		k.dst, k.host, k.many = netip.Prefix{}, 0, true
		s = c.sums[k]
	}
	c.sums[k] = sum{s.up + up, s.down + down, s.conns + 1}
	return true
}

// Take returns what has come together since the last call and starts again. Run, Seq and the times are the caller's.
func (c *Collector) Take(lease func(mac string) string) *wire.Report {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := &wire.Report{V: wire.Version, Status: c.st, Devices: []wire.Device{}, Rows: make([]wire.Row, 0, len(c.sums))}
	c.st = wire.Status{Acct: c.st.Acct, Events: c.st.Events, Names: c.st.Names, Entries: c.st.Entries, Uncounted: c.st.Uncounted, RoundMS: c.st.RoundMS, Error: c.st.Error}
	ip := map[MAC]netip.Addr{}
	for a, n := range c.neigh {
		if old, ok := ip[n.mac]; a.Is4() && (!ok || a.Less(old)) {
			ip[n.mac] = a
		}
	}
	index := map[MAC]int{}
	device := func(mac MAC, net uint8) int {
		i, ok := index[mac]
		if !ok {
			i = len(r.Devices)
			index[mac] = i
			d := wire.Device{MAC: mac.String(), Net: c.nets[net].Name}
			if a, ok := ip[mac]; ok {
				d.IP = a.String()
			}
			if lease != nil {
				d.Name = wire.CleanName(lease(d.MAC))
			}
			r.Devices = append(r.Devices, d)
		}
		return i
	}
	for mac, net := range c.present {
		if len(r.Devices) < wire.MaxDevices {
			device(mac, net)
		}
	}
	for k, s := range c.sums {
		if _, ok := index[k.mac]; !ok && len(r.Devices) >= wire.MaxDevices || len(r.Rows) >= wire.MaxRows {
			continue
		}
		row := wire.Row{Dev: device(k.mac, k.net), Class: classNames[k.class], Up: s.up, Down: s.down, Conns: s.conns}
		if k.many {
			row.Net = wire.Many
		} else if k.dst.IsValid() {
			row.Net = k.dst.String()
		}
		if h := c.text[k.host]; h != "" {
			row.Hosts = strings.Split(h, "\n")
		}
		r.Rows = append(r.Rows, row)
	}
	clear(c.sums)
	clear(c.present)
	return r
}
