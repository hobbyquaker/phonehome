// Package nettest tests the feeder against a real kernel, in network namespaces of its own: `make test-kernel`. Nothing
// here touches the network of the machine it runs on.
package nettest

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/unix"

	"github.com/hobbyquaker/phonehome/internal/ctnl"
	"github.com/hobbyquaker/phonehome/internal/dnsread"
	"github.com/hobbyquaker/phonehome/internal/feeder"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

func needNamespace(t *testing.T) {
	if os.Getenv("PHONEHOME_NETNS") != "1" {
		t.Skip("only in a namespace: make test-kernel")
	}
	list, err := net.Interfaces()
	if err != nil || len(list) > 1 && list[1].Name != "media" && list[1].Name != "wan" {
		t.Fatal("this is not an empty namespace, refusing to change it")
	}
}

func sh(t *testing.T, format string, args ...any) string {
	t.Helper()
	cmd := fmt.Sprintf(format, args...)
	out, err := exec.Command("sh", "-ec", cmd).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", cmd, err, out)
	}
	return string(out)
}

func set(t *testing.T, name string, v int) {
	t.Helper()
	if err := os.WriteFile("/proc/sys/net/netfilter/"+name, []byte(strconv.Itoa(v)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func nla(typ uint16, v ...[]byte) []byte {
	b := make([]byte, 4)
	for _, x := range v {
		b = append(b, x...)
	}
	binary.NativeEndian.PutUint16(b, uint16(len(b)))
	binary.NativeEndian.PutUint16(b[2:], typ)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

func be16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }

// fill puts invented connections into the table of this namespace.
func fill(t *testing.T, n int) {
	t.Helper()
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_NETFILTER)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUFFORCE, 4<<20) //nolint:errcheck
	const nested = 1 << 15
	reply := make([]byte, 4096)
	for i := range n {
		dev := netip.AddrFrom4([4]byte{10, 0, 2, byte(10 + i%30)}).AsSlice()
		dst := netip.AddrFrom4([4]byte{198, byte(18 + i%2), byte(i / 7 % 200), byte(i%250 + 1)}).AsSlice()
		sport := be16(uint16(1024 + i))
		tuple := func(typ uint16, a, b, p, q []byte) []byte {
			return nla(typ|nested, nla(1|nested, nla(1, a), nla(2, b)), nla(2|nested, nla(1, []byte{17}), nla(2, p), nla(3, q)))
		}
		body := append([]byte{unix.AF_INET, 0, 0, 0}, tuple(1, dev, dst, sport, be16(443))...)
		body = append(body, tuple(2, dst, dev, be16(443), sport)...)
		body = append(body, nla(7, binary.BigEndian.AppendUint32(nil, 3600))...)
		msg := make([]byte, 16)
		binary.NativeEndian.PutUint32(msg, uint32(16+len(body)))
		binary.NativeEndian.PutUint16(msg[4:], unix.NFNL_SUBSYS_CTNETLINK<<8)
		binary.NativeEndian.PutUint16(msg[6:], unix.NLM_F_REQUEST|unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
		if err := unix.Sendto(fd, append(msg, body...), 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
			t.Fatal(err)
		}
		k, _, err := unix.Recvfrom(fd, reply, 0)
		if err != nil || k < 20 {
			t.Fatal(k, err)
		}
		if e := int32(binary.NativeEndian.Uint32(reply[16:])); e != 0 {
			t.Fatalf("connection %d: %v", i, unix.Errno(-e))
		}
	}
}

func mediaNetwork(t *testing.T) {
	sh(t, `ip link set lo up; ip link add media type veth peer name far; ip addr add 10.0.2.1/24 dev media; ip link set media up; ip link set far up`)
	for i := range 30 {
		sh(t, "ip neigh add 10.0.2.%d lladdr 00:00:5e:00:53:%02x dev media nud permanent", 10+i, i)
	}
}

type server struct {
	*httptest.Server
	mu      sync.Mutex
	reports []wire.Report
	levels  map[string]string
}

func newServer(t *testing.T) *server {
	s := &server{levels: map[string]string{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var x wire.Report
		if err := json.NewDecoder(r.Body).Decode(&x); err != nil || x.Check() != nil {
			t.Error("report:", err, x.Check())
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.reports = append(s.reports, x)
		json.NewEncoder(w).Encode(wire.Reply{Levels: s.levels}) //nolint:errcheck
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *server) all() []wire.Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]wire.Report{}, s.reports...)
}

// start runs the real program, the way the unit does.
func start(t *testing.T, s *server, env ...string) {
	t.Helper()
	token := t.TempDir() + "/token"
	os.WriteFile(token, []byte(strings.Repeat("t", 40)), 0o600) //nolint:errcheck
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, os.Getenv("PHONEHOME_FEEDER"))
	cmd.Env = append([]string{"PHF_SERVER=" + s.URL, "PHF_TOKEN_FILE=" + token, "PHF_INTERFACES=media=media", "PHF_INTERVAL=5", "GOMEMLIMIT=40MiB"}, env...)
	cmd.Stderr = os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); cmd.Wait() }) //nolint:errcheck
}

func (s *server) wait(t *testing.T, n int) []wire.Report {
	t.Helper()
	for end := time.Now().Add(time.Duration(n+3) * 6 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if l := s.all(); len(l) >= n {
			return l
		}
	}
	t.Fatal("no reports")
	return nil
}

func TestMeasure(t *testing.T) {
	needNamespace(t)
	n, _ := strconv.Atoi(os.Getenv("ENTRIES"))
	if n == 0 {
		t.Skip("ENTRIES")
	}
	mediaNetwork(t)
	set(t, "nf_conntrack_acct", 1)
	fill(t, n)
	s := newServer(t)
	for i := range 30 {
		s.levels[fmt.Sprintf("00:00:5e:00:53:%02x", i)] = "services"
	}
	start(t, s, "PHF_MAX_CONNECTIONS="+os.Getenv("LIMIT"), "PHF_DNS_INTERFACES=media")
	const rounds = 13
	list := s.wait(t, rounds)
	first, last := list[2].Status, list[rounds-1].Status
	var ms []int
	for _, r := range list[2:] {
		ms = append(ms, r.Status.RoundMS)
	}
	t.Logf("MEASURED entries=%d limit=%s skipped=%t: processor %.2f ms per round, round %v ms, largest memory %.1f MB",
		last.Entries, os.Getenv("LIMIT"), last.Skipped > 0, float64(last.CPUMS-first.CPUMS)/float64(rounds-3), ms, float64(last.MemKB)/1024)
	if last.Entries < n || !last.Acct {
		t.Errorf("%+v", last)
	}
}

// TestTraffic builds a small house: a device, this router with NAT, and an outside. It sends known amounts and compares.
func TestTraffic(t *testing.T) {
	needNamespace(t)
	if os.Getenv("ENTRIES") != "" {
		t.Skip()
	}
	set(t, "nf_conntrack_acct", 1)
	side := func(name string) int {
		cmd := exec.Command("unshare", "-n", "sleep", "300")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() }) //nolint:errcheck
		mine, _ := os.Readlink("/proc/self/ns/net")
		for {
			if other, err := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", cmd.Process.Pid)); err == nil && other != mine {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		sh(t, "ip link add %s type veth peer name eth0 netns %d; ip link set %s up", name, cmd.Process.Pid, name)
		return cmd.Process.Pid
	}
	device, outside := side("media"), side("wan")
	sh(t, `ip link set lo up; ip addr add 10.0.2.1/24 dev media; ip -6 addr add 2001:db8:2::1/64 dev media nodad
		ip addr add 192.0.2.1/24 dev wan; ip -6 addr add 2001:db8:9::1/64 dev wan nodad; echo 1 >/proc/sys/net/ipv4/ip_forward; echo 1 >/proc/sys/net/ipv6/conf/all/forwarding
		ip route add 198.18.0.0/16 via 192.0.2.2; ip -6 route add 2001:2:0::/48 via 2001:db8:9::2
		nft 'table ip n { chain p { type nat hook postrouting priority 100; oifname "wan" masquerade; }; }'
		nft 'table inet f { chain f { type filter hook forward priority 0; ct state invalid drop; }; }'`)
	in := func(pid int, format string, args ...any) string {
		return sh(t, "nsenter -t %d -n sh -ec '%s'", pid, fmt.Sprintf(format, args...))
	}
	in(device, `ip link set eth0 address 00:00:5e:00:53:01; ip link set eth0 up; ip addr add 10.0.2.5/24 dev eth0; ip route add default via 10.0.2.1
		ip -6 addr add 2001:db8:2::beef/64 dev eth0 nodad; ip -6 route add default via 2001:db8:2::1`)
	in(outside, `ip link set lo up; ip link set eth0 up; ip addr add 192.0.2.2/24 dev eth0; ip addr add 198.18.1.1/16 dev lo; ip addr add 198.18.2.1/32 dev lo
		ip -6 addr add 2001:db8:9::2/64 dev eth0 nodad; ip -6 addr add 2001:2:0::1/48 dev lo nodad; ip -6 route add 2001:db8:2::/64 via 2001:db8:9::1`)
	me, _ := os.Executable()
	peer := func(pid int, mode string, args ...string) *exec.Cmd {
		c := exec.Command("nsenter", append([]string{"-t", strconv.Itoa(pid), "-n", me, "-test.run", "TestPeer"}, args...)...)
		c.Env = append(os.Environ(), "PEER="+mode)
		c.Stderr = os.Stderr
		return c
	}
	srv := peer(outside, "server")
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Process.Kill(); srv.Wait() }) //nolint:errcheck
	time.Sleep(500 * time.Millisecond)

	// A DNS server of our own on the router, as dnsmasq is.
	dns, err := net.ListenPacket("udp", "10.0.2.1:53")
	if err != nil {
		t.Fatal(err)
	}
	defer dns.Close()
	go serveDNS(dns)

	k := ctnl.NewKernel()
	c := feeder.NewCollector(k, []feeder.Network{{Interface: "media", Name: "media", Limit: wire.Services}}, feeder.DefaultLimits)
	c.SetLevels(map[feeder.MAC]wire.Level{{0, 0, 0x5e, 0, 0x53, 1}: wire.Services})
	stop := make(chan struct{})
	defer close(stop)
	if os.Getenv("EVENTS") == "1" {
		go func() {
			if err := k2(stop, c); err != nil {
				t.Error("end messages:", err)
			}
		}()
	}
	r, err := dnsread.Open([]string{"media"})
	if err != nil {
		t.Fatal(err)
	}
	go r.Run(stop, c.Packet) //nolint:errcheck
	in(device, "ping -c1 -W2 10.0.2.1 >/dev/null; ping -6 -c1 -W2 2001:db8:2::1 >/dev/null")
	time.Sleep(200 * time.Millisecond)
	if err := c.Round(); err != nil {
		t.Fatal(err)
	}
	c.Take(nil)
	counted := func() (up, down uint64) {
		out := sh(t, `sed -n 's/^ *wan: *//p' /proc/net/dev | awk '{print $9, $1, $10, $2}'`)
		var v [4]uint64
		fmt.Sscan(out, &v[0], &v[1], &v[2], &v[3]) //nolint:errcheck
		return v[0] - 14*v[2], v[1] - 14*v[3]      // conntrack counts from the IP header on
	}
	up0, down0 := counted()
	for _, args := range [][]string{{"api.vendor.example", "198.18.1.1:443", "200000", "3000000"}, {"", "198.18.2.1:443", "5000", "100"}, {"", "[2001:2:0::1]:443", "70000", "900000"}} {
		p := peer(device, "client", "-test.count=1")
		p.Env = append(p.Env, "HOST="+args[0], "ADDR="+args[1], "UP="+args[2], "DOWN="+args[3])
		if out, err := p.Output(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	time.Sleep(300 * time.Millisecond)
	up1, down1 := counted()
	if err := c.Round(); err != nil {
		t.Fatal(err)
	}
	rep := c.Take(nil)
	var up, down uint64
	named := false
	for _, x := range rep.Rows {
		t.Logf("%+v", x)
		up, down = up+x.Up, down+x.Down
		named = named || x.Net == "198.18.1.0/24" && len(x.Hosts) == 1 && x.Hosts[0] == "api.vendor.example" && x.Down > 3000000
	}
	t.Logf("MEASURED wire: up %d down %d, feeder: up %d down %d (events %s, late %d)", up1-up0, down1-down0, up, down, os.Getenv("EVENTS"), rep.Status.LateUp)
	near := func(a, b uint64) bool { return a <= b+b/100 && b <= a+a/100+500 }
	if !near(up, up1-up0) || !near(down, down1-down0) || !named {
		t.Error("the numbers do not match, or the name is missing")
	}

	// How much is missed when connections come and go between two rounds.
	short := peer(device, "short")
	short.Env = append(short.Env, "ADDR=198.18.1.1")
	up0, down0 = counted()
	out, err := short.Output()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wait := 45 * time.Second // as if the last round had been long ago
	time.Sleep(wait)
	up1, down1 = counted()
	if err := c.Round(); err != nil {
		t.Fatal(err)
	}
	rep = c.Take(nil)
	by := map[string]uint64{}
	for _, x := range rep.Rows {
		by[x.Class] += x.Up + x.Down
	}
	t.Logf("MEASURED %s after short connections (events %s): wire %d bytes, feeder %v", wait, os.Getenv("EVENTS"), up1-up0+down1-down0, by)
	if os.Getenv("EVENTS") == "1" && (by["dns"] == 0 || by["web"] == 0 || by["ntp"] == 0) {
		t.Error("with end messages nothing may be missing")
	}
}

func k2(stop chan struct{}, c *feeder.Collector) error {
	return ctnl.NewKernel().Ends(stop, 2000, c.Ended)
}

func serveDNS(l net.PacketConn) {
	b := make([]byte, 512)
	for {
		n, from, err := l.ReadFrom(b)
		if err != nil {
			return
		}
		var m dnsmessage.Message
		if m.Unpack(b[:n]) != nil || len(m.Questions) != 1 {
			continue
		}
		m.Response = true
		if q := m.Questions[0]; q.Type == dnsmessage.TypeA {
			m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 60}, Body: &dnsmessage.AResource{A: [4]byte{198, 18, 1, 1}}}}
		}
		m.Additionals = nil
		if out, err := m.Pack(); err == nil {
			l.WriteTo(out, from) //nolint:errcheck
		}
	}
}

// TestPeer is no test: it is the program that runs in the other namespaces.
func TestPeer(t *testing.T) {
	switch os.Getenv("PEER") {
	case "server":
		for _, port := range []string{"53", "123"} {
			u, err := net.ListenPacket("udp", "198.18.1.1:"+port)
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				b := make([]byte, 2048)
				for {
					n, from, err := u.ReadFrom(b)
					if err != nil {
						return
					}
					u.WriteTo(b[:n], from) //nolint:errcheck
				}
			}()
		}
		l, err := net.Listen("tcp", ":443")
		if err != nil {
			t.Fatal(err)
		}
		for {
			c, err := l.Accept()
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				defer c.Close()
				var n [2]uint64
				if binary.Read(c, binary.BigEndian, &n) != nil {
					return
				}
				io.CopyN(io.Discard, c, int64(n[0])) //nolint:errcheck
				c.Write(make([]byte, n[1]))          //nolint:errcheck
				io.Copy(io.Discard, c)               //nolint:errcheck
			}()
		}
	case "client":
		up, _ := strconv.Atoi(os.Getenv("UP"))
		down, _ := strconv.Atoi(os.Getenv("DOWN"))
		if h := os.Getenv("HOST"); h != "" {
			res := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "udp", "10.0.2.1:53")
			}}
			if a, err := res.LookupHost(context.Background(), h+"."); err != nil || len(a) != 1 {
				t.Fatal(a, err)
			}
		}
		exchange(t, os.Getenv("ADDR"), up, down, false)
	case "short":
		a := os.Getenv("ADDR")
		for range 20 {
			exchange(t, a+":443", 1000, 1000, true)
		}
		for _, port := range []string{"53", "123"} {
			for range 20 {
				c, err := net.Dial("udp", a+":"+port)
				if err != nil {
					t.Fatal(err)
				}
				c.SetDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck
				c.Write(make([]byte, 100))                     //nolint:errcheck
				if _, err := c.Read(make([]byte, 200)); err != nil {
					t.Fatal(err)
				}
				c.Close()
			}
		}
	default:
		t.Skip("only as a helper")
	}
}

func exchange(t *testing.T, addr string, up, down int, reset bool) {
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	binary.Write(c, binary.BigEndian, [2]uint64{uint64(up), uint64(down)}) //nolint:errcheck
	c.Write(make([]byte, up))                                              //nolint:errcheck
	if _, err := io.CopyN(io.Discard, c, int64(down)); err != nil {
		t.Fatal(err)
	}
	if reset {
		c.(*net.TCPConn).SetLinger(0) //nolint:errcheck
	}
}
