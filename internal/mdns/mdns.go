// Package mdns asks the devices in the house for their model, the way a phone does that looks for something to play on
// (AirPlay, Google Cast). The questions go to the local network only.
package mdns

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Seen is what a device has told about itself in one service.
type Seen struct {
	MAC   string // empty if it did not tell; Apple devices tell a made-up one
	IP    netip.Addr
	Model string
	Name  string // what its owner or its maker called it
	Kind  string // as in internal/store Kinds, if only one kind of device offers the service
	Rank  int    // the lower, the more its words count
}

// service is a service to ask for, and where in its answer something useful is.
type service struct {
	name  string
	model []string // fields; what they say is put together
	label string   // field with the name; empty or not there: the name of the service itself
	mac   string
	kind  string
}

// The most exact first. Not in here, because it says something wrong or could make a computer a thing: _device-info (Samba calls itself a Mac),
// _hap and _matter (servers offer them for other devices), _ipp (every computer that shares a printer).
var services = []service{
	{name: "_airplay._tcp.local.", model: []string{"model"}, mac: "deviceid"},
	{name: "_raop._tcp.local.", model: []string{"am"}},
	{name: "_googlecast._tcp.local.", model: []string{"md"}, label: "fn"},
	{name: "_companion-link._tcp.local.", model: []string{"rpmd"}},
	{name: "_homeconnect._tcp.local.", model: []string{"brand", "vib"}, mac: "mac", kind: "appliance"},
	{name: "_esphomelib._tcp.local.", model: []string{"platform", "board"}, label: "friendly_name", mac: "mac", kind: "thing"},
	{name: "_elg._tcp.local.", model: []string{"md"}, kind: "thing"},
	{name: "_aqara._tcp.local.", model: []string{"md"}, kind: "thing"},
	{name: "_pdl-datastream._tcp.local.", model: []string{"ty"}, kind: "thing"}, // printers only
}

const (
	maxAnswers = 2000 // packets of one round
	maxSeen    = 500
)

var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

func question() ([]byte, error) {
	m := dnsmessage.Message{}
	for _, s := range services {
		n, err := dnsmessage.NewName(s.name)
		if err != nil {
			return nil, err
		}
		m.Questions = append(m.Questions, dnsmessage.Question{Name: n, Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET | 1<<15}) // answer to us, not to everybody
	}
	return m.Pack()
}

// Look asks and listens for a few seconds.
func Look(ctx context.Context) ([]Seen, error) {
	raw, err := question()
	if err != nil {
		return nil, fmt.Errorf("mdns: %w", err)
	}
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, fmt.Errorf("mdns: %w", err)
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	var out []Seen
	buf := make([]byte, 9000)
	for round, got := 0, 0; round < 3; round++ {
		if _, err := c.WriteToUDP(raw, group); err != nil {
			return out, fmt.Errorf("mdns: %w", err)
		}
		if err := c.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			return out, fmt.Errorf("mdns: %w", err)
		}
		for ; got < maxAnswers && len(out) < maxSeen; got++ {
			n, from, err := c.ReadFromUDPAddrPort(buf)
			if err != nil {
				if ctx.Err() != nil {
					return out, ctx.Err()
				}
				break // the time is up
			}
			out = append(out, parse(buf[:n], from.Addr().Unmap())...)
		}
	}
	return out, nil
}

// parse reads one answer. from may be a router that passes answers on between networks, so an address in the answer counts more.
func parse(b []byte, from netip.Addr) []Seen {
	var p dnsmessage.Parser
	if _, err := p.Start(b); err != nil || p.SkipAllQuestions() != nil {
		return nil
	}
	hosts, targets, texts := map[string]netip.Addr{}, map[string]string{}, map[string][]string{}
	var order []string
	section := func(next func() (dnsmessage.ResourceHeader, error), skip func() error) {
		for {
			h, err := next()
			if err != nil {
				return
			}
			full := h.Name.String()
			name := strings.ToLower(full)
			switch h.Type {
			case dnsmessage.TypeA:
				r, err := p.AResource()
				if err != nil {
					return
				}
				hosts[name] = netip.AddrFrom4(r.A)
			case dnsmessage.TypeSRV:
				r, err := p.SRVResource()
				if err != nil {
					return
				}
				targets[name] = strings.ToLower(r.Target.String())
			case dnsmessage.TypeTXT:
				r, err := p.TXTResource()
				if err != nil {
					return
				}
				if _, ok := texts[name]; !ok {
					order = append(order, full)
				}
				texts[name] = r.TXT
			default:
				if skip() != nil {
					return
				}
			}
		}
	}
	section(p.AnswerHeader, p.SkipAnswer)
	if p.SkipAllAnswers() != nil {
		return nil
	}
	section(p.AuthorityHeader, p.SkipAuthority)
	if p.SkipAllAuthorities() != nil {
		return nil
	}
	section(p.AdditionalHeader, p.SkipAdditional)

	var out []Seen
	for _, full := range order {
		name := strings.ToLower(full)
		for rank, s := range services {
			// The end is ASCII: it is as long in both.
			at := len(full) - len(s.name) - 1
			if at < 1 || !strings.EqualFold(full[at:], "."+s.name) {
				continue
			}
			fields := map[string]string{}
			for _, t := range texts[name] {
				k, v, _ := strings.Cut(t, "=")
				fields[strings.ToLower(k)] = v
			}
			x := Seen{IP: from, Kind: s.kind, Rank: rank, Name: full[:at]}
			if s.name == "_raop._tcp.local." {
				_, x.Name, _ = strings.Cut(x.Name, "@") // before it is the address
			}
			if v := fields[s.label]; v != "" {
				x.Name = v
			}
			var model []string
			for _, f := range s.model {
				model = append(model, fields[f])
			}
			x.Name, x.Model, x.MAC = clean(x.Name), clean(strings.Join(model, " ")), address(fields[s.mac])
			if a, ok := hosts[targets[name]]; ok {
				x.IP = a
			}
			out = append(out, x)
		}
	}
	return out
}

// address reads a MAC address with or without colons.
func address(s string) string {
	if len(s) == 12 {
		s = s[:4] + "." + s[4:8] + "." + s[8:]
	}
	if m, err := net.ParseMAC(s); err == nil && len(m) == 6 {
		return m.String()
	}
	return ""
}

func clean(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r == '\uFFFD' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "")))
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return s
}
