package feeder

import (
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/hobbyquaker/phonehome/internal/dnsread"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

const (
	maxNames = 20000 // entries of "this device knows this address as"
	maxTexts = 8000  // different names
	// Programs keep an address longer than the DNS allows. Too short, and connections lose their name; too long, and
	// an address that has moved on gets a wrong one.
	minNameAge = 10 * time.Minute
	maxNameAge = 24 * time.Hour
)

type nameKey struct {
	mac  MAC
	addr netip.Addr
}

type known struct {
	host  uint32
	until time.Time
}

// hosts of one address, the newest first. More than one that is still valid means: it cannot be told apart.
type nameEntry [wire.MaxHosts]known

// Packet takes an IP packet with a DNS answer. Whether the device may be looked at is decided before the answer is
// read: for a phone nothing but the receiver of the packet is looked at.
func (c *Collector) Packet(b []byte) {
	client, msg, err := dnsread.Split(b)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	n, ok := c.neigh[client.Unmap()]
	if !ok || !c.haveLevels || c.level(n.mac, n.net) != wire.Services {
		return
	}
	if dnsread.Parse(msg, &c.answer) != nil {
		return
	}
	c.learn(n.mac, &c.answer, c.now())
}

func (c *Collector) learn(mac MAC, a *dnsread.Answer, now time.Time) {
	until := now.Add(min(max(a.TTL, minNameAge), maxNameAge))
	id, ok := c.intern(a.Name)
	if !ok {
		c.st.LostNames++
		return
	}
	for _, ip := range a.Addrs {
		if c.local(ip) {
			continue
		}
		k := nameKey{mac, ip}
		e, old := c.names[k]
		if !old && len(c.names) >= maxNames {
			c.st.LostNames++
			continue
		}
		at := slices.IndexFunc(e[:], func(x known) bool { return x.host == id })
		if at < 0 {
			at = len(e) - 1 // the oldest makes room
		}
		copy(e[1:at+1], e[:at])
		e[0] = known{id, until}
		c.names[k] = e
	}
}

// intern gives a name (or several, joined by a line break) a number. 0 is "no name".
func (c *Collector) intern(s string) (uint32, bool) {
	if id, ok := c.textID[s]; ok {
		return id, true
	}
	if len(c.textID) >= maxTexts {
		return 0, false
	}
	c.lastText++
	c.textID[s], c.text[c.lastText] = c.lastText, s
	return c.lastText, true
}

// nameOf returns the name under which a device got an address. A connection that is seen for the first time now began
// up to a round ago, so a name that has just run out still counts.
func (c *Collector) nameOf(mac MAC, ip netip.Addr, now time.Time) uint32 {
	e, ok := c.names[nameKey{mac, ip}]
	if !ok {
		return 0
	}
	var list []string
	for _, k := range e {
		if k.host != 0 && now.Before(k.until.Add(2*time.Minute)) {
			if len(list) == 0 {
				list = make([]string, 0, len(e))
			}
			list = append(list, c.text[k.host])
		}
	}
	if len(list) == 0 {
		return 0
	}
	slices.Sort(list)
	id, _ := c.intern(strings.Join(list, "\n"))
	return id
}

// forgetNames drops what has run out, and the texts nobody refers to any more.
func (c *Collector) forgetNames(now time.Time) {
	used := map[uint32]bool{}
	for k, e := range c.names {
		live := false
		for i := range e {
			if e[i].host == 0 {
				continue
			}
			if now.After(e[i].until.Add(2 * time.Minute)) {
				e[i] = known{}
				continue
			}
			live, used[e[i].host] = true, true
		}
		if !live {
			delete(c.names, k)
		} else {
			c.names[k] = e
		}
	}
	for _, x := range c.conns {
		used[x.host] = true
	}
	for k := range c.sums {
		used[k.host] = true
	}
	for id, s := range c.text {
		if !used[id] {
			delete(c.text, id)
			delete(c.textID, s)
		}
	}
}

// forgetDevice drops every name of a device that may no longer be looked at closely, and folds its sums into one.
func (c *Collector) forgetDevice(mac MAC, off bool) {
	for k := range c.names {
		if k.mac == mac {
			delete(c.names, k)
		}
	}
	var all sum
	var net uint8
	for k, s := range c.sums {
		if k.mac == mac {
			all.up, all.down, all.conns, net = all.up+s.up, all.down+s.down, all.conns+s.conns, k.net
			delete(c.sums, k)
		}
	}
	if !off && all != (sum{}) {
		c.sums[sumKey{mac: mac, net: net}] = all
	}
	for k, x := range c.conns {
		if x.mac == mac && x.host != 0 {
			x.host = 0
			c.conns[k] = x
		}
	}
}
