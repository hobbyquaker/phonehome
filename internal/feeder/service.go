package feeder

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/hobbyquaker/phonehome/internal/ctnl"
	"github.com/hobbyquaker/phonehome/internal/dnsread"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// Client sends reports.
type Client struct {
	url, token string
	http       *http.Client
}

// NewClient checks the server's certificate against the system's authorities, plus those of a file if one is given.
func NewClient(server, token, caFile string) (*Client, error) {
	tr := &http.Transport{TLSHandshakeTimeout: 10 * time.Second, MaxIdleConns: 1, IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: false}
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			return nil, err
		}
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s: no certificate in it", caFile)
		}
		tr.TLSClientConfig.RootCAs = pool
	}
	return &Client{strings.TrimRight(server, "/") + "/feed/v1", token, &http.Client{Transport: tr, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil // a redirect could carry the token elsewhere
}

// Refused: the server has read the report and does not want it. Sending it again would change nothing.
type Refused struct{ Text string }

func (r *Refused) Error() string { return "the server refuses the report: " + r.Text }

// Send delivers one report and returns the levels of the devices.
func (c *Client) Send(ctx context.Context, r *wire.Report) (map[MAC]wire.Level, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return nil, &Refused{err.Error()}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, wire.MaxReply+1))
	switch {
	case resp.StatusCode == http.StatusBadRequest, resp.StatusCode == http.StatusRequestEntityTooLarge, resp.StatusCode == http.StatusUnprocessableEntity:
		return nil, &Refused{fmt.Sprintf("%s %.200q", resp.Status, raw)}
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, errors.New("the server does not accept the token")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("the server answers %s", resp.Status)
	case err != nil:
		return nil, err
	}
	// From here on the server has the report, whatever its answer looks like.
	levels, err := parseReply(raw)
	if err != nil {
		slog.Warn("the answer of the server is of no use, the levels stay as they were", "err", err)
		return nil, nil
	}
	return levels, nil
}

func parseReply(raw []byte) (map[MAC]wire.Level, error) {
	var reply wire.Reply
	if len(raw) > wire.MaxReply {
		return nil, errors.New("too long")
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return nil, err
	}
	if reply.Levels == nil || len(reply.Levels) > 2*wire.MaxDevices {
		return nil, errors.New("no levels, or too many")
	}
	out := make(map[MAC]wire.Level, len(reply.Levels))
	for s, l := range reply.Levels {
		level, err := wire.ParseLevel(l)
		if err != nil || !wire.ValidMAC(s) {
			return nil, fmt.Errorf("%.40q: %.40q", s, l)
		}
		var mac MAC
		hex.Decode(mac[:], []byte(strings.ReplaceAll(s, ":", ""))) //nolint:errcheck // checked above
		out[mac] = level
	}
	return out, nil
}

// Leases reads the names in dnsmasq's file. The file is only read, and only when it has changed.
type Leases struct {
	Path  string
	stamp time.Time
	names map[string]string
}

// Refresh reads the file again if necessary.
func (l *Leases) Refresh() error {
	if l.Path == "" {
		return nil
	}
	info, err := os.Stat(l.Path)
	if err != nil {
		return err
	}
	if info.ModTime().Equal(l.stamp) {
		return nil
	}
	f, err := os.Open(l.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	l.names, l.stamp = parseLeases(f), info.ModTime()
	return nil
}

func parseLeases(r io.Reader) map[string]string {
	names := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(r, 1<<20))
	for sc.Scan() && len(names) < wire.MaxDevices {
		// expiry mac address name client-id; IPv6 leases have a number instead of the MAC
		if f := strings.Fields(sc.Text()); len(f) >= 4 && f[3] != "*" && wire.ValidMAC(strings.ToLower(f[1])) {
			names[strings.ToLower(f[1])] = f[3]
		}
	}
	return names
}

// Name returns the name a device gave when it asked for an address.
func (l *Leases) Name(mac string) string { return l.names[mac] }

// Options of a Service.
type Options struct {
	Networks []Network
	Limits   Limits
	Every    time.Duration
	Buffer   int
	Events   bool
	DNS      []string // interfaces on which DNS answers are read; none: no names
	Leases   string
	Version  string
	Usage    func() (memKB, cpuMS int64)
}

// Service runs the rounds and sends the reports.
type Service struct {
	Collector *Collector
	opt       Options
	client    *Client
	src       ctnl.Source
	log       *slog.Logger
	leases    Leases
	run       string

	mu     sync.Mutex // guards buf and seq
	buf    Buffer
	seq    uint64
	wake   chan struct{}
	began  time.Time
	last   moment // end of the last report
	warned map[string]time.Time
}

// New wires a service.
func New(src ctnl.Source, client *Client, opt Options, log *slog.Logger) *Service {
	id := make([]byte, 16)
	rand.Read(id) //nolint:errcheck // never fails
	return &Service{Collector: NewCollector(src, opt.Networks, opt.Limits), opt: opt, client: client, src: src, log: log, leases: Leases{Path: opt.Leases},
		run: hex.EncodeToString(id), buf: Buffer{Max: opt.Buffer}, wake: make(chan struct{}, 1), began: time.Now(), warned: map[string]time.Time{}}
}

// warn logs the same trouble once an hour, not once a minute.
func (s *Service) warn(what string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at, ok := s.warned[what]; ok && time.Since(at) < time.Hour {
		return
	}
	s.warned[what] = time.Now()
	s.log.Warn(what, "err", err)
}

// Tick does one round and queues its report.
func (s *Service) Tick() {
	if err := s.Collector.Round(); err != nil {
		s.warn("round failed", err)
	}
	if err := s.leases.Refresh(); err != nil {
		s.warn("DHCP leases", err)
	}
	now := moment{time.Now().Round(0), time.Since(s.began)}
	r := s.Collector.Take(s.leases.Name)
	s.stamp(r, now)
	if !r.Status.Acct {
		s.warn("nothing can be counted: the kernel does not count bytes", errors.New("net.netfilter.nf_conntrack_acct is 0"))
	}
	s.mu.Lock()
	s.buf.Add(r)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// moment is a time by both clocks: the one on the wall, which can be set, and the one that only runs.
type moment struct {
	wall time.Time
	run  time.Duration
}

// stamp gives a report its number and its times. The length comes from the clock that only runs, so a clock that is
// set moves the report but does not stretch it.
func (s *Service) stamp(r *wire.Report, now moment) {
	length := s.opt.Every
	if !s.last.wall.IsZero() {
		length = now.run - s.last.run
		if jump := now.wall.Sub(s.last.wall) - length; jump.Abs() > time.Minute {
			r.Status.ClockJump = int64(jump.Seconds())
		}
	}
	s.last = now
	s.mu.Lock()
	s.seq++
	r.Run, r.Seq = s.run, s.seq
	s.mu.Unlock()
	r.To = now.wall.Unix()
	r.From = r.To - int64(length.Seconds())
	r.Status.Version = s.opt.Version
	if s.opt.Usage != nil {
		r.Status.MemKB, r.Status.CPUMS = s.opt.Usage()
	}
}

// Deliver sends what waits until nothing is left or something fails.
func (s *Service) Deliver(ctx context.Context) error {
	for ctx.Err() == nil {
		s.mu.Lock()
		r := s.buf.Next()
		s.mu.Unlock()
		if r == nil {
			return nil
		}
		levels, err := s.client.Send(ctx, r)
		var refused *Refused
		if err != nil && !errors.As(err, &refused) {
			return err
		}
		if refused != nil {
			s.warn("report dropped", err)
		}
		s.mu.Lock()
		if s.buf.Next() == r { // it may have been dropped meanwhile, to make room
			s.buf.Done(refused != nil)
		}
		s.mu.Unlock()
		if levels != nil {
			if reduced := s.Collector.SetLevels(levels); len(reduced) > 0 {
				s.mu.Lock()
				s.buf.Reduce(reduced)
				s.mu.Unlock()
			}
		}
	}
	return ctx.Err()
}

// Run works until ctx ends.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	k, isKernel := s.src.(*ctnl.Kernel)
	names := false
	if len(s.opt.DNS) > 0 {
		if r, err := dnsread.Open(s.opt.DNS); err != nil {
			s.log.Error("no names: DNS answers cannot be read", "err", err)
		} else {
			names, r.Lost = true, s.Collector.LostNames
			wg.Go(func() {
				defer r.Close()
				if err := r.Run(ctx.Done(), s.Collector.Packet); err != nil {
					s.log.Error("DNS answers are no longer read", "err", err)
				}
				s.Collector.SetModes(s.opt.Events && isKernel, false)
			})
		}
	}
	s.Collector.SetModes(s.opt.Events && isKernel, names)
	if s.opt.Events && isKernel {
		wg.Go(func() { s.ends(ctx, k) })
	}
	wg.Go(func() { s.sender(ctx) })
	s.Tick()
	t := time.NewTicker(s.opt.Every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-t.C:
			s.Tick()
		}
	}
}

func (s *Service) ends(ctx context.Context, k *ctnl.Kernel) {
	for ctx.Err() == nil {
		err := k.Ends(ctx.Done(), 2000, s.Collector.Ended)
		if err == nil {
			return
		}
		s.Collector.LostEnds()
		if !errors.Is(err, ctnl.ErrOverrun) {
			s.warn("end messages", err)
		}
		// Too much at once: leave it to the rounds for a while.
		select {
		case <-ctx.Done():
		case <-time.After(s.opt.Every):
		}
	}
}

func (s *Service) sender(ctx context.Context) {
	wait := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		}
		err := s.Deliver(ctx)
		if err == nil {
			if wait > 0 {
				s.log.Info("the server takes reports again")
				clear(s.warned)
			}
			wait = 0
			continue
		}
		if ctx.Err() != nil {
			return
		}
		s.warn("report not delivered, it waits in memory", err)
		wait = min(max(2*wait, 5*time.Second), 5*time.Minute)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}
