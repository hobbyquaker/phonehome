package ctnl

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	ctGet        = unix.NFNL_SUBSYS_CTNETLINK<<8 | 1
	ctDelete     = unix.NFNL_SUBSYS_CTNETLINK<<8 | 2
	groupDestroy = 3 // NFNLGRP_CONNTRACK_DESTROY
	proc         = "/proc/sys/net/netfilter/"
)

// Kernel reads the network namespace the program runs in. Reading connections needs CAP_NET_ADMIN.
type Kernel struct{ buf []byte }

// NewKernel returns the source.
func NewKernel() *Kernel { return &Kernel{buf: make([]byte, 64<<10)} }

func procInt(name string) (int, error) {
	raw, err := os.ReadFile(proc + name)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(raw)))
}

// Accounting implements Source.
func (k *Kernel) Accounting() (bool, error) {
	n, err := procInt("nf_conntrack_acct")
	return n == 1, err
}

// Count implements Source.
func (k *Kernel) Count() (int, error) { return procInt("nf_conntrack_count") }

func open(family int, wait time.Duration) (int, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, family)
	if err != nil {
		return -1, fmt.Errorf("netlink socket: %w", err)
	}
	tv := unix.NsecToTimeval(wait.Nanoseconds())
	if err = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv); err == nil {
		err = unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK})
	}
	if err != nil {
		unix.Close(fd) //nolint:errcheck
		return -1, fmt.Errorf("netlink socket: %w", err)
	}
	return fd, nil
}

var errStop = errors.New("stop")

// messages splits what one recvmsg returned.
func messages(b []byte, f func(typ uint16, body []byte) error) error {
	for len(b) >= unix.NLMSG_HDRLEN {
		n := int(binary.NativeEndian.Uint32(b))
		if n < unix.NLMSG_HDRLEN || n > len(b) {
			return errShort
		}
		typ, body := binary.NativeEndian.Uint16(b[4:]), b[unix.NLMSG_HDRLEN:n]
		switch typ {
		case unix.NLMSG_DONE:
			return errStop
		case unix.NLMSG_ERROR:
			if len(body) < 4 {
				return errShort
			}
			if errno := -int32(binary.NativeEndian.Uint32(body)); errno != 0 {
				return syscall.Errno(errno)
			}
		case unix.NLMSG_OVERRUN:
			return unix.ENOBUFS
		default:
			if err := f(typ, body); err != nil {
				return err
			}
		}
		b = b[min((n+3)&^3, len(b)):]
	}
	return nil
}

func (k *Kernel) dump(family int, typ uint16, request []byte, f func(typ uint16, body []byte) error) error {
	fd, err := open(family, 5*time.Second)
	if err != nil {
		return err
	}
	defer unix.Close(fd) //nolint:errcheck // closing in the middle ends the dump in the kernel
	msg := make([]byte, unix.NLMSG_HDRLEN, unix.NLMSG_HDRLEN+len(request))
	binary.NativeEndian.PutUint32(msg, uint32(cap(msg)))
	binary.NativeEndian.PutUint16(msg[4:], typ)
	binary.NativeEndian.PutUint16(msg[6:], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	if err := unix.Sendto(fd, append(msg, request...), 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return err
	}
	for {
		n, _, flags, from, err := unix.Recvmsg(fd, k.buf, nil, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if a, ok := from.(*unix.SockaddrNetlink); !ok || a.Pid != 0 {
			continue // only the kernel is believed
		}
		if flags&unix.MSG_TRUNC != 0 || n == 0 {
			return errShort
		}
		if err := messages(k.buf[:n], f); err != nil {
			if errors.Is(err, errStop) {
				return nil
			}
			return err
		}
	}
}

// Dump implements Source.
func (k *Kernel) Dump(f func(*Flow) bool) error {
	var flow Flow
	err := k.dump(unix.NETLINK_NETFILTER, ctGet, []byte{unix.AF_UNSPEC, 0, 0, 0}, func(_ uint16, body []byte) error {
		if err := ParseFlow(body, &flow); err != nil {
			return err
		}
		if !f(&flow) {
			return errStop
		}
		return nil
	})
	if errors.Is(err, unix.EPERM) {
		return fmt.Errorf("reading connections needs CAP_NET_ADMIN: %w", err)
	}
	return err
}

// Neighbours implements Source.
func (k *Kernel) Neighbours() ([]Neighbour, error) {
	list, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	names := make(map[int]string, len(list))
	for _, i := range list {
		names[i.Index] = i.Name
	}
	var out []Neighbour
	err = k.dump(unix.NETLINK_ROUTE, unix.RTM_GETNEIGH, make([]byte, unix.SizeofNdMsg), func(typ uint16, b []byte) error {
		if typ != unix.RTM_NEWNEIGH || len(b) < unix.SizeofNdMsg {
			return nil
		}
		index, state := int(int32(binary.NativeEndian.Uint32(b[4:]))), binary.NativeEndian.Uint16(b[8:])
		if state&(unix.NUD_INCOMPLETE|unix.NUD_FAILED|unix.NUD_NOARP) != 0 {
			return nil
		}
		n, hasMAC := Neighbour{Interface: names[index]}, false
		err := attrs(b[unix.SizeofNdMsg:], func(typ uint16, v []byte) (err error) {
			switch typ {
			case unix.NDA_DST:
				n.Addr, err = addr(v)
			case unix.NDA_LLADDR:
				hasMAC = copy(n.MAC[:], v) == 6 && len(v) == 6
			}
			return err
		})
		if err == nil && hasMAC && n.Addr.IsValid() {
			out = append(out, n)
		}
		return err
	})
	return out, err
}

// Addresses implements Source.
func (k *Kernel) Addresses() ([]Address, error) {
	list, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []Address
	for _, i := range list {
		as, err := i.Addrs()
		if err != nil {
			return nil, err
		}
		for _, a := range as {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, _ := netip.AddrFromSlice(n.IP)
			ones, _ := n.Mask.Size()
			if ip = ip.Unmap(); ip.IsValid() && ones <= ip.BitLen() {
				out = append(out, Address{i.Name, netip.PrefixFrom(ip, ones)})
			}
		}
	}
	return out, nil
}

// Ends calls f for every connection the kernel forgets, with its last counters, until stop is closed or something
// fails. It returns ErrOverrun when messages were lost; the caller decides whether to go on. limit is the number of
// messages per second beyond which it also gives up with ErrOverrun: a scan of the network must not keep it busy.
func (k *Kernel) Ends(stop <-chan struct{}, limit int, f func([]Flow)) error {
	fd, err := open(unix.NETLINK_NETFILTER, 500*time.Millisecond)
	if err != nil {
		return err
	}
	defer unix.Close(fd) //nolint:errcheck
	// Room for a burst while a round holds the lock.
	if unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUFFORCE, 1<<20) != nil {
		unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 1<<20) //nolint:errcheck // then with the usual size
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_NETLINK, unix.NETLINK_ADD_MEMBERSHIP, groupDestroy); err != nil {
		return fmt.Errorf("end messages: %w", err)
	}
	buf, flows := make([]byte, 64<<10), make([]Flow, 0, 64)
	second, n := time.Now(), 0
	for {
		select {
		case <-stop:
			return nil
		default:
		}
		got, _, flags, from, err := unix.Recvmsg(fd, buf, nil, 0)
		switch {
		case errors.Is(err, unix.EAGAIN), errors.Is(err, unix.EINTR):
			continue
		case errors.Is(err, unix.ENOBUFS):
			return ErrOverrun
		case err != nil:
			return err
		case flags&unix.MSG_TRUNC != 0:
			return errShort
		}
		if a, ok := from.(*unix.SockaddrNetlink); !ok || a.Pid != 0 {
			continue
		}
		flows = flows[:0]
		err = messages(buf[:got], func(typ uint16, body []byte) error {
			if typ != ctDelete {
				return nil
			}
			flows = append(flows, Flow{})
			return ParseFlow(body, &flows[len(flows)-1])
		})
		if err != nil {
			return err
		}
		f(flows)
		n += len(flows)
		if now := time.Now(); now.Sub(second) >= time.Second {
			second, n = now, 0
		} else if n > limit {
			return ErrOverrun
		}
	}
}
