// Package operators knows whose networks the addresses of the internet are in. The list lies on the own disk and is
// fetched as a whole, so nobody outside learns which addresses are looked up.
//
// Format and source: iptoasn.com, ip2asn-combined.tsv.gz, Public Domain (PDDL 1.0).
package operators

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Source is where Update fetches the list by default.
const Source = "https://iptoasn.com/data/ip2asn-combined.tsv.gz"

// Entry is the operator of a network.
type Entry struct {
	ASN     uint32
	Country string
	Name    string
}

type v4 struct {
	from, to uint32
	op       uint32
	cc       [2]byte
}

// v6 keeps the first 64 bits, which is more than anybody announces.
type v6 struct {
	from, to uint64
	op       uint32
	cc       [2]byte
}

type table struct {
	v4  []v4
	v6  []v6
	ops []Entry // without country
}

// DB is the list. The zero value and nil know nothing.
type DB struct {
	path string

	mu    sync.RWMutex
	t     *table
	stamp time.Time
	err   error
}

// Open reads the list. A missing or broken file is no reason not to start: then every operator is unknown, and Status
// says why.
func Open(path string) *DB {
	d := &DB{path: path}
	d.Reload() //nolint:errcheck // kept for Status
	return d
}

// Reload reads the file again if it has changed. The old list stays if the new one is broken.
func (d *DB) Reload() error {
	if d.path == "" {
		return nil
	}
	err := func() error {
		info, err := os.Stat(d.path)
		if err != nil {
			return err
		}
		d.mu.RLock()
		same := d.t != nil && info.ModTime().Equal(d.stamp)
		d.mu.RUnlock()
		if same {
			return nil
		}
		f, err := os.Open(d.path)
		if err != nil {
			return err
		}
		defer f.Close()
		t, err := read(f)
		if err != nil {
			return err
		}
		d.mu.Lock()
		d.t, d.stamp = t, info.ModTime()
		d.mu.Unlock()
		return nil
	}()
	d.mu.Lock()
	d.err = err
	d.mu.Unlock()
	return err
}

// Status describes the list: how many networks, from when, and the last error.
func (d *DB) Status() (networks int, at time.Time, err error) {
	if d == nil {
		return 0, time.Time{}, nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.t != nil {
		networks = len(d.t.v4) + len(d.t.v6)
	}
	return networks, d.stamp, d.err
}

const (
	maxUnpacked = 400 << 20
	maxLines    = 5 << 20
)

func read(r io.Reader) (*table, error) {
	br := bufio.NewReader(r)
	if head, _ := br.Peek(2); bytes.Equal(head, []byte{0x1f, 0x8b}) {
		z, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		br = bufio.NewReader(z)
	}
	t, index := &table{}, map[uint32]uint32{}
	sc := bufio.NewScanner(io.LimitReader(br, maxUnpacked))
	lines, bad := 0, 0
	for sc.Scan() {
		if lines++; lines > maxLines {
			return nil, errors.New("too many lines")
		}
		f := strings.Split(sc.Text(), "\t")
		if len(f) < 5 {
			bad++
			continue
		}
		from, err1 := netip.ParseAddr(f[0])
		to, err2 := netip.ParseAddr(f[1])
		asn, err3 := strconv.ParseUint(f[2], 10, 32)
		if err1 != nil || err2 != nil || err3 != nil || from.Is4() != to.Is4() || to.Less(from) {
			bad++
			continue
		}
		if asn == 0 {
			continue // not in use
		}
		op, ok := index[uint32(asn)]
		if !ok {
			op = uint32(len(t.ops))
			index[uint32(asn)] = op
			t.ops = append(t.ops, Entry{ASN: uint32(asn), Name: clean(f[4], uint32(asn))})
		}
		var cc [2]byte
		if len(f[3]) == 2 {
			cc = [2]byte{f[3][0], f[3][1]}
		}
		if from.Is4() {
			a, b := from.As4(), to.As4()
			t.v4 = append(t.v4, v4{binary.BigEndian.Uint32(a[:]), binary.BigEndian.Uint32(b[:]), op, cc})
		} else {
			a, b := from.As16(), to.As16()
			t.v6 = append(t.v6, v6{binary.BigEndian.Uint64(a[:]), binary.BigEndian.Uint64(b[:]), op, cc})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(t.v4)+len(t.v6) == 0 || bad > lines/100 {
		return nil, fmt.Errorf("this is not a list of networks and operators (%d of %d lines unreadable)", bad, lines)
	}
	sort.Slice(t.v4, func(i, j int) bool { return t.v4[i].from < t.v4[j].from })
	sort.Slice(t.v6, func(i, j int) bool { return t.v6[i].from < t.v6[j].from })
	return t, nil
}

var handle = regexp.MustCompile(`^[A-Z0-9][A-Za-z0-9_.-]*$`)

// clean makes "HETZNER-AS Hetzner Online GmbH" readable.
func clean(s string, asn uint32) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if _, after, ok := strings.Cut(s, " - "); ok && after != "" {
		s = after
	} else if h, after, ok := strings.Cut(s, " "); ok && handle.MatchString(h) && strings.ToUpper(h) == h {
		s = after
	}
	if r := []rune(s); len(r) > 60 {
		s = string(r[:59]) + "…"
	}
	if s == "" {
		s = fmt.Sprintf("AS%d", asn)
	}
	return s
}

// Lookup finds the operator of an address.
func (d *DB) Lookup(a netip.Addr) (Entry, bool) {
	if d == nil {
		return Entry{}, false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.t == nil {
		return Entry{}, false
	}
	found := func(op uint32, cc [2]byte) (Entry, bool) {
		e := d.t.ops[op]
		if cc[0] != 0 {
			e.Country = string(cc[:])
		}
		return e, true
	}
	if a = a.Unmap(); a.Is4() {
		b := a.As4()
		x := binary.BigEndian.Uint32(b[:])
		i := sort.Search(len(d.t.v4), func(i int) bool { return d.t.v4[i].from > x }) - 1
		if i >= 0 && x <= d.t.v4[i].to {
			return found(d.t.v4[i].op, d.t.v4[i].cc)
		}
		return Entry{}, false
	}
	b := a.As16()
	x := binary.BigEndian.Uint64(b[:])
	i := sort.Search(len(d.t.v6), func(i int) bool { return d.t.v6[i].from > x }) - 1
	if i >= 0 && x <= d.t.v6[i].to {
		return found(d.t.v6[i].op, d.t.v6[i].cc)
	}
	return Entry{}, false
}

// Update fetches the whole list, checks it and puts it in place of the old one. least is the number of networks below
// which the new list is not believed.
func Update(ctx context.Context, url, path string, least int) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "phonehome") // nothing about us
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s answers %s", url, resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".operators-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, maxUnpacked))
	if err != nil {
		return 0, err
	}
	if resp.ContentLength > 0 && n != resp.ContentLength {
		return 0, errors.New("the download is incomplete")
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	t, err := read(tmp)
	if err != nil {
		return 0, err
	}
	count := len(t.v4) + len(t.v6)
	if count < least {
		return 0, fmt.Errorf("only %d networks, at least %d are expected; the old list stays", count, least)
	}
	if err := errors.Join(tmp.Chmod(0o644), tmp.Sync()); err != nil {
		return 0, err
	}
	return count, os.Rename(tmp.Name(), path)
}
