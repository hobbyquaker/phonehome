package dnsread

import (
	"errors"
	"fmt"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	adProtocol = 0xfffff000     // SKF_AD_OFF + SKF_AD_PROTOCOL
	adPktType  = 0xfffff000 + 4 // SKF_AD_PKTTYPE
	snap       = 4096           // no longer answer is of interest
	buffer     = 256 << 10      // what the kernel keeps for us; the rest is dropped there
	perSecond  = 500            // answers looked at in a second
	pause      = 500 * time.Millisecond
	outgoing   = unix.PACKET_OUTGOING
	etherAll   = unix.ETH_P_ALL
	etherIPv4  = unix.ETH_P_IP
	etherIPv6  = unix.ETH_P_IPV6
	ldb        = unix.BPF_LD | unix.BPF_B | unix.BPF_ABS
	ldh        = unix.BPF_LD | unix.BPF_H | unix.BPF_ABS
	ldhx       = unix.BPF_LD | unix.BPF_H | unix.BPF_IND
	ldw        = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
	jeq        = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
	jset       = unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K
	ret        = unix.BPF_RET | unix.BPF_K
	headerLenX = unix.BPF_LDX | unix.BPF_B | unix.BPF_MSH
)

// The filter runs in the kernel, so that no other packet is ever copied to this program: only what leaves towards the
// devices, comes from port 53 over UDP or TCP, and is no fragment.
var filter = []unix.SockFilter{
	/*  0 */ {Code: ldw, K: adPktType},
	/*  1 */ {Code: jeq, K: outgoing, Jf: 16},
	/*  2 */ {Code: ldw, K: adProtocol},
	/*  3 */ {Code: jeq, K: etherIPv4, Jf: 8},
	/*  4 */ {Code: ldb, K: 9},
	/*  5 */ {Code: jeq, K: 17, Jt: 1},
	/*  6 */ {Code: jeq, K: 6, Jf: 11},
	/*  7 */ {Code: ldh, K: 6},
	/*  8 */ {Code: jset, K: 0x3fff, Jt: 9},
	/*  9 */ {Code: headerLenX, K: 0},
	/* 10 */ {Code: ldhx, K: 0},
	/* 11 */ {Code: jeq, K: 53, Jt: 7, Jf: 6},
	/* 12 */ {Code: jeq, K: etherIPv6, Jf: 5},
	/* 13 */ {Code: ldb, K: 6},
	/* 14 */ {Code: jeq, K: 17, Jt: 1},
	/* 15 */ {Code: jeq, K: 6, Jf: 2},
	/* 16 */ {Code: ldh, K: 40},
	/* 17 */ {Code: jeq, K: 53, Jt: 1},
	/* 18 */ {Code: ret, K: 0},
	/* 19 */ {Code: ret, K: snap},
}

func htons(v uint16) uint16 { return v<<8 | v>>8 }

// Reader listens on some interfaces.
type Reader struct {
	fds  []int
	Lost func(n int) // called with the number of answers dropped
}

// Open needs CAP_NET_RAW, only here. An interface that does not exist is an error.
func Open(names []string) (*Reader, error) {
	r := &Reader{Lost: func(int) {}}
	for _, name := range names {
		if err := r.add(name); err != nil {
			r.Close()
			return nil, fmt.Errorf("DNS answers on %s: %w", name, err)
		}
	}
	return r, nil
}

func (r *Reader) add(name string) error {
	i, err := net.InterfaceByName(name)
	if err != nil {
		return err
	}
	// Protocol 0: nothing arrives before the filter is in place.
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.EPERM) {
			return fmt.Errorf("needs CAP_NET_RAW: %w", err)
		}
		return err
	}
	r.fds = append(r.fds, fd)
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: (*unix.SockFilter)(unsafe.Pointer(&filter[0]))}
	if err := unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &prog); err != nil {
		return fmt.Errorf("filter: %w", err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, buffer/2); err != nil { // the kernel doubles it
		return err
	}
	tv := unix.NsecToTimeval(pause.Nanoseconds())
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv); err != nil {
		return err
	}
	return unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: htons(etherAll), Ifindex: i.Index})
}

// Close ends all listeners.
func (r *Reader) Close() {
	for _, fd := range r.fds {
		unix.Close(fd) //nolint:errcheck
	}
	r.fds = nil
}

// Run calls f for every packet until stop is closed, one goroutine per interface. The packet is only valid during the
// call.
func (r *Reader) Run(stop <-chan struct{}, f func(packet []byte)) error {
	done := make(chan error, len(r.fds))
	for _, fd := range r.fds {
		go func() { done <- r.read(fd, stop, f) }()
	}
	var first error
	for range r.fds {
		if err := <-done; err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (r *Reader) read(fd int, stop <-chan struct{}, f func([]byte)) error {
	buf := make([]byte, snap)
	second, n := time.Now(), 0
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		got, _, err := unix.Recvfrom(fd, buf, 0)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			r.stats(fd)
			continue
		}
		if err != nil {
			return err
		}
		f(buf[:got])
		n++
		if since := time.Since(second); since >= time.Second {
			second, n = time.Now(), 0
			r.stats(fd)
		} else if n >= perSecond {
			// A flood: sleep for the rest of the second. The kernel's buffer fills and drops, which is what it is for.
			time.Sleep(time.Second - since)
		}
	}
}

// stats asks how much the kernel had to drop; asking sets it back to zero.
func (r *Reader) stats(fd int) {
	if s, err := unix.GetsockoptTpacketStats(fd, unix.SOL_PACKET, unix.PACKET_STATISTICS); err == nil && s.Drops > 0 {
		r.Lost(int(s.Drops))
	}
}
