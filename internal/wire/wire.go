// Package wire is what the feeder on the router sends to the server, and what comes back. Both sides check it: the
// server does not trust a report, the feeder does not trust an answer.
package wire

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
)

// Version of the format. The server refuses others with a sentence that says which side is older.
const Version = 1

// Limits. The feeder stays below them, the server refuses what is above.
const (
	MaxRows    = 5000
	MaxDevices = 2000
	MaxHosts   = 3 // names per row; more than one means: it was one of these
	MaxBody    = 4 << 20
	MaxReply   = 256 << 10
)

// Level is how closely a device is looked at.
type Level uint8

// The levels. The zero value is the careful middle: an unknown device counts as a person's.
const (
	Totals   Level = iota // one sum, no destinations
	Services              // sums per destination network and host name
	Off                   // not even a sum
)

var levelNames = map[Level]string{Totals: "totals", Services: "services", Off: "off"}

func (l Level) String() string { return levelNames[l] }

// ParseLevel reads a level.
func ParseLevel(s string) (Level, error) {
	for l, n := range levelNames {
		if n == s {
			return l, nil
		}
	}
	return Totals, fmt.Errorf("unknown level %q, there are off, totals and services", s)
}

// Cap returns l, but nothing finer than limit.
func (l Level) Cap(limit Level) Level {
	if l == Off || limit == Off {
		return Off
	}
	if l == Services && limit == Services {
		return Services
	}
	return Totals
}

// The classes of protocol and port.
const (
	Web     = "web"
	QUIC    = "quic"
	DNS     = "dns"
	DoT     = "dot"
	MQTT    = "mqtt"
	NTP     = "ntp"
	Mail    = "mail"
	SSH     = "ssh"
	Telnet  = "telnet"
	Push    = "push"
	ICMP    = "icmp"
	Inbound = "inbound" // opened from outside
	Other   = "other"
)

var classes = map[string]bool{Web: true, QUIC: true, DNS: true, DoT: true, MQTT: true, NTP: true, Mail: true, SSH: true, Telnet: true, Push: true, ICMP: true, Inbound: true, Other: true}

// Many stands for the destinations beyond the limit of one report.
const Many = "*"

// Report is what one or more rounds have summed up. It holds no single connection.
type Report struct {
	V int `json:"v"`
	// Run and Seq make a report that is sent twice count once. Run is random for every start of the feeder.
	Run     string   `json:"run"`
	Seq     uint64   `json:"seq"`
	From    int64    `json:"from"` // Unix seconds, the clock of the router
	To      int64    `json:"to"`
	Status  Status   `json:"status"`
	Devices []Device `json:"devices"`
	Rows    []Row    `json:"rows"`
}

// Device is a device seen in the time of the report.
type Device struct {
	MAC  string `json:"mac"`
	Net  string `json:"net"`
	IP   string `json:"ip,omitempty"`   // IPv4, to find it in NetBox
	Name string `json:"name,omitempty"` // from the DHCP leases
}

// Row is a sum.
type Row struct {
	Dev   int    `json:"d"`           // index in Devices
	Net   string `json:"n,omitempty"` // destination: a /24 or /48, Many, or empty for "all of it"
	Class string `json:"c,omitempty"`
	// Hosts is the name this device asked the DNS for before it connected. Several: the address belongs to all of
	// them and nobody can say which one it was.
	Hosts []string `json:"h,omitempty"`
	Up    uint64   `json:"u"`
	Down  uint64   `json:"r"`
	Conns uint32   `json:"k"` // connections with traffic in this time
}

// Status is how the feeder is doing.
type Status struct {
	Version string `json:"version"`
	// Acct: the kernel counts bytes. Without it there is nothing to add up, which is not the same as no traffic.
	Acct      bool `json:"acct"`
	Events    bool `json:"events"`
	Names     bool `json:"names"`     // DNS answers are read
	Entries   int  `json:"entries"`   // connections in the table at the last round
	Uncounted int  `json:"uncounted"` // of these, without a counter (opened before counting was switched on)
	RoundMS   int  `json:"round_ms"`
	// Since the last report:
	Skipped     int    `json:"skipped"`      // rounds left out because the table was too large
	Aborted     int    `json:"aborted"`      // rounds cut off at the time limit
	Failed      int    `json:"failed"`       // rounds with an error
	Restarts    int    `json:"restarts"`     // times the counting had to begin anew
	LostEvents  int    `json:"lost_events"`  // times the kernel dropped end messages
	LostNames   int    `json:"lost_names"`   // DNS answers dropped: too many at once, or the table is full
	LostReports int    `json:"lost_reports"` // reports dropped from the full buffer
	UnknownUp   uint64 `json:"unknown_up"`   // bytes of addresses without a known device
	UnknownDown uint64 `json:"unknown_down"`
	LateUp      uint64 `json:"late_up"` // bytes known only thanks to end messages; polling alone would miss them
	LateDown    uint64 `json:"late_down"`
	ClockJump   int64  `json:"clock_jump"` // seconds
	Error       string `json:"error,omitempty"`
	MemKB       int64  `json:"mem_kb"`
	CPUMS       int64  `json:"cpu_ms"` // since the start of the feeder
}

// Reply tells the feeder how closely to look. A device that is not in it gets Totals.
type Reply struct {
	Levels map[string]string `json:"levels"`
}

var (
	macForm  = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)
	netForm  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	runForm  = regexp.MustCompile(`^[0-9a-f]{16,64}$`)
	hostForm = regexp.MustCompile(`^[a-z0-9_-]{1,63}(\.[a-z0-9_-]{1,63})+$`)
)

// ValidMAC reports whether s looks like the kernel writes it.
func ValidMAC(s string) bool { return macForm.MatchString(s) }

// ValidNet reports whether s can name a network.
func ValidNet(s string) bool { return netForm.MatchString(s) }

// ValidHost reports whether s is a host name in lower case with at least one dot. Others are never recorded.
func ValidHost(s string) bool { return len(s) <= 253 && hostForm.MatchString(s) }

// CleanName makes a name of a DHCP lease harmless: printable, no longer than 63 characters.
func CleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 63 {
		s = string(r[:63])
	}
	return s
}

// maxBytes per row: about a year at 10 Gbit/s. Anything above is a mistake and would spoil every sum it is in.
const maxBytes = 1 << 55

// Check refuses a report that breaks the rules above.
func (r *Report) Check() error {
	switch {
	case r.V != Version:
		return fmt.Errorf("format %d, expected %d", r.V, Version)
	case !runForm.MatchString(r.Run) || r.Seq == 0 || r.Seq > 1<<62:
		return errors.New("run or seq")
	case r.From <= 0 || r.To < r.From || r.To > 1<<40:
		return errors.New("from and to")
	case len(r.Rows) > MaxRows || len(r.Devices) > MaxDevices:
		return errors.New("too many rows or devices")
	case len(r.Status.Version) > 64 || len(r.Status.Error) > 500:
		return errors.New("status")
	}
	seen := make(map[string]bool, len(r.Devices))
	for i, d := range r.Devices {
		if !ValidMAC(d.MAC) || !ValidNet(d.Net) || seen[d.MAC] {
			return fmt.Errorf("device %d", i)
		}
		if a, err := netip.ParseAddr(d.IP); d.IP != "" && (err != nil || !a.Is4()) {
			return fmt.Errorf("device %d: ip", i)
		}
		seen[d.MAC] = true
	}
	for i, x := range r.Rows {
		if x.Dev < 0 || x.Dev >= len(r.Devices) || x.Up > maxBytes || x.Down > maxBytes || len(x.Hosts) > MaxHosts {
			return fmt.Errorf("row %d", i)
		}
		if x.Net == "" {
			if x.Class != "" || len(x.Hosts) > 0 {
				return fmt.Errorf("row %d: details without destination", i)
			}
			continue
		}
		if !classes[x.Class] {
			return fmt.Errorf("row %d: class", i)
		}
		for _, h := range x.Hosts {
			if !ValidHost(h) {
				return fmt.Errorf("row %d: host name", i)
			}
		}
		if x.Net == Many {
			continue
		}
		// Only whole networks. A single address is refused, so that no feeder can bring one in.
		p, err := netip.ParsePrefix(x.Net)
		if err != nil || p != p.Masked() || p.Bits() != Bits(p.Addr()) {
			return fmt.Errorf("row %d: destination", i)
		}
	}
	return nil
}

// Bits is the size of a destination network: /24 for IPv4, /48 for IPv6.
func Bits(a netip.Addr) int {
	if a.Is4() {
		return 24
	}
	return 48
}
