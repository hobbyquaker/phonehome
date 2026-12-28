// Package dnsread reads the answers of a DNS server as they pass, to know under which name a device knows an address.
// It never sends anything and never waits for anybody: what comes too fast is dropped.
package dnsread

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/hobbyquaker/phonehome/internal/wire"
)

// Answer is what one packet says: the name that was asked for and the addresses it has. CNAMEs in between are left out.
type Answer struct {
	Name  string
	Addrs []netip.Addr
	TTL   time.Duration // the shortest
}

var (
	errNoAnswer = errors.New("not an answer with addresses")
	errPacket   = errors.New("not a readable packet")
)

const maxRecords = 64 // per answer; more are ignored

// Parse reads a DNS message. A truncated one counts as far as it is complete. The library follows compression pointers
// only a limited number of times.
func Parse(b []byte, a *Answer) error {
	*a = Answer{Addrs: a.Addrs[:0]}
	var p dnsmessage.Parser
	h, err := p.Start(b)
	if err != nil {
		return err
	}
	if !h.Response || h.OpCode != 0 || h.RCode != dnsmessage.RCodeSuccess {
		return errNoAnswer
	}
	q, err := p.Question()
	if err != nil {
		return err
	}
	if q.Class != dnsmessage.ClassINET || (q.Type != dnsmessage.TypeA && q.Type != dnsmessage.TypeAAAA) {
		return errNoAnswer
	}
	a.Name = strings.TrimSuffix(strings.ToLower(q.Name.String()), ".")
	if !wire.ValidHost(a.Name) {
		return errNoAnswer
	}
	if err := p.SkipAllQuestions(); err != nil {
		return err
	}
	for range maxRecords {
		rh, err := p.AnswerHeader()
		if err != nil {
			break // the end, or cut off here
		}
		var ip netip.Addr
		switch {
		case rh.Class == dnsmessage.ClassINET && rh.Type == dnsmessage.TypeA:
			r, err := p.AResource()
			if err != nil {
				return done(a)
			}
			ip = netip.AddrFrom4(r.A)
		case rh.Class == dnsmessage.ClassINET && rh.Type == dnsmessage.TypeAAAA:
			r, err := p.AAAAResource()
			if err != nil {
				return done(a)
			}
			ip = netip.AddrFrom16(r.AAAA).Unmap()
		default:
			if p.SkipAnswer() != nil {
				return done(a)
			}
			continue
		}
		a.Addrs = append(a.Addrs, ip)
		if ttl := time.Duration(rh.TTL) * time.Second; len(a.Addrs) == 1 || ttl < a.TTL {
			a.TTL = ttl
		}
	}
	return done(a)
}

func done(a *Answer) error {
	if len(a.Addrs) == 0 {
		return errNoAnswer
	}
	return nil
}

// Split takes an IP packet from port 53 apart: who it is for, and the DNS message in it. Of TCP only an answer that
// fits into one segment is read; nothing is put together.
func Split(b []byte) (client netip.Addr, msg []byte, err error) {
	if len(b) < 20 {
		return client, nil, errPacket
	}
	var proto byte
	var rest []byte
	switch b[0] >> 4 {
	case 4:
		n := int(b[0]&15) * 4
		if n < 20 || len(b) < n || binary.BigEndian.Uint16(b[6:])&0x3fff != 0 { // a fragment
			return client, nil, errPacket
		}
		client, proto, rest = netip.AddrFrom4([4]byte(b[16:20])), b[9], b[n:]
	case 6:
		if len(b) < 40 {
			return client, nil, errPacket
		}
		client, proto, rest = netip.AddrFrom16([16]byte(b[24:40])), b[6], b[40:]
	default:
		return client, nil, errPacket
	}
	switch proto {
	case 17:
		if len(rest) < 8 || binary.BigEndian.Uint16(rest) != 53 {
			return client, nil, errPacket
		}
		return client, rest[8:], nil
	case 6:
		if len(rest) < 20 || binary.BigEndian.Uint16(rest) != 53 {
			return client, nil, errPacket
		}
		n := int(rest[12]>>4) * 4
		if n < 20 || len(rest) < n+2 {
			return client, nil, errPacket
		}
		if rest = rest[n:]; int(binary.BigEndian.Uint16(rest)) != len(rest)-2 {
			return client, nil, errPacket
		}
		return client, rest[2:], nil
	}
	return client, nil, errPacket
}
