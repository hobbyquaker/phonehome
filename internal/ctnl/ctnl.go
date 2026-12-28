// Package ctnl reads the kernel's table of connections, its table of neighbours and its addresses. It only ever asks:
// there is no function in it that changes anything.
package ctnl

import (
	"encoding/binary"
	"errors"
	"net/netip"
)

// Flow is one entry of the table. Orig is the direction of the first packet.
type Flow struct {
	ID       uint32
	Proto    uint8
	OrigSrc  netip.Addr
	OrigDst  netip.Addr
	ReplySrc netip.Addr // differs from OrigDst when the destination was rewritten
	SrcPort  uint16
	DstPort  uint16
	// Counted: the kernel has counters for this entry.
	Counted    bool
	OrigBytes  uint64
	ReplyBytes uint64
}

// Neighbour is an address and the network card behind it.
type Neighbour struct {
	Interface string
	Addr      netip.Addr
	MAC       [6]byte
}

// Address is an address of the router itself with its network.
type Address struct {
	Interface string
	Prefix    netip.Prefix // the address, not masked
}

// Source is where a feeder reads. The kernel is one; tests and the simulator have others.
type Source interface {
	// Accounting reports whether the kernel counts the bytes of new connections.
	Accounting() (bool, error)
	// Count is the number of entries, without reading them.
	Count() (int, error)
	// Dump calls f for every entry until f returns false. The Flow is only valid during the call.
	Dump(f func(*Flow) bool) error
	Neighbours() ([]Neighbour, error)
	Addresses() ([]Address, error)
}

// ErrOverrun: the kernel had more end messages than the buffer holds and dropped some.
var ErrOverrun = errors.New("end messages were lost")

var errShort = errors.New("netlink: message ends too early")

// attrs walks over netlink attributes. Broken lengths end the walk with an error, never with a panic.
func attrs(b []byte, f func(typ uint16, v []byte) error) error {
	for len(b) >= 4 {
		n := int(binary.NativeEndian.Uint16(b))
		if n < 4 || n > len(b) {
			return errShort
		}
		if err := f(binary.NativeEndian.Uint16(b[2:])&0x3fff, b[4:n]); err != nil {
			return err
		}
		b = b[min((n+3)&^3, len(b)):]
	}
	return nil
}

// Attribute numbers of linux/netfilter/nfnetlink_conntrack.h.
const (
	ctaTupleOrig, ctaTupleReply, ctaCountersOrig, ctaCountersReply, ctaID = 1, 2, 9, 10, 12
	ctaTupleIP, ctaTupleProto                                             = 1, 2
	ctaV4Src, ctaV4Dst, ctaV6Src, ctaV6Dst                                = 1, 2, 3, 4
	ctaProtoNum, ctaSrcPort, ctaDstPort                                   = 1, 2, 3
	ctaBytes                                                              = 2
)

type tuple struct {
	src, dst     netip.Addr
	proto        uint8
	sport, dport uint16
}

func addr(v []byte) (netip.Addr, error) {
	a, ok := netip.AddrFromSlice(v)
	if !ok {
		return a, errShort
	}
	return a, nil
}

func parseTuple(b []byte, t *tuple) error {
	return attrs(b, func(typ uint16, v []byte) error {
		switch typ {
		case ctaTupleIP:
			return attrs(v, func(typ uint16, v []byte) (err error) {
				switch typ {
				case ctaV4Src, ctaV6Src:
					t.src, err = addr(v)
				case ctaV4Dst, ctaV6Dst:
					t.dst, err = addr(v)
				}
				return err
			})
		case ctaTupleProto:
			return attrs(v, func(typ uint16, v []byte) error {
				switch {
				case typ == ctaProtoNum && len(v) >= 1:
					t.proto = v[0]
				case typ == ctaSrcPort && len(v) >= 2:
					t.sport = binary.BigEndian.Uint16(v)
				case typ == ctaDstPort && len(v) >= 2:
					t.dport = binary.BigEndian.Uint16(v)
				}
				return nil
			})
		}
		return nil
	})
}

// ParseFlow reads the body of a conntrack message, after the netlink header.
func ParseFlow(b []byte, f *Flow) error {
	*f = Flow{}
	if len(b) < 4 { // struct nfgenmsg
		return errShort
	}
	var orig, reply tuple
	counters := 0
	err := attrs(b[4:], func(typ uint16, v []byte) error {
		switch typ {
		case ctaTupleOrig:
			return parseTuple(v, &orig)
		case ctaTupleReply:
			return parseTuple(v, &reply)
		case ctaCountersOrig, ctaCountersReply:
			return attrs(v, func(t uint16, v []byte) error {
				if t != ctaBytes {
					return nil
				}
				if len(v) < 8 {
					return errShort
				}
				if counters++; typ == ctaCountersOrig {
					f.OrigBytes = binary.BigEndian.Uint64(v)
				} else {
					f.ReplyBytes = binary.BigEndian.Uint64(v)
				}
				return nil
			})
		case ctaID:
			if len(v) < 4 {
				return errShort
			}
			f.ID = binary.BigEndian.Uint32(v)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !orig.src.IsValid() || !orig.dst.IsValid() || !reply.src.IsValid() {
		return errShort
	}
	f.Proto, f.OrigSrc, f.OrigDst, f.ReplySrc = orig.proto, orig.src, orig.dst, reply.src
	f.SrcPort, f.DstPort, f.Counted = orig.sport, orig.dport, counters == 2
	return nil
}
