// Package rules turns a destination into something with a name: a service, or at least whose machine it is. It never
// guesses. What is not known is called unknown, and every answer says what it was recognised by.
package rules

import (
	_ "embed"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/hobbyquaker/phonehome/internal/operators"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

//go:embed services.yml
var builtin []byte

// The kinds of a destination.
const (
	Service  = "service"
	Operator = "operator"
	Unknown  = "unknown"
	Total    = "total" // a device without details
)

// What a destination was recognised by.
const (
	ByName      = "name"
	ByNet       = "net"
	ByASN       = "asn" // the network belongs to the service itself
	ByPort      = "port"
	ByOperator  = "operator"
	ByAmbiguous = "ambiguous" // several names, not of one service: only the operator is certain
	ByNothing   = ""
)

// Rule is an entry of the file.
type Rule struct {
	Key      string   `yaml:"key"`
	Name     string   `yaml:"name"`
	Kind     string   `yaml:"kind"`
	Names    []string `yaml:"names"`
	Nets     []string `yaml:"nets"`
	ASN      []uint32 `yaml:"asn"`
	Shared   bool     `yaml:"shared"`
	Resolver bool     `yaml:"resolver"`
	Source   string   `yaml:"source"`
}

// Dest is the answer.
type Dest struct {
	Kind     string
	Key      string
	Name     string
	By       string
	Shared   bool
	Resolver bool
	Country  string // of the network, two letters or empty
	Operator string // whose network it is, also for a service
	ASN      uint32
}

type pattern struct {
	glob string
	rule *Rule
}

// Set is what a file, or two, say.
type Set struct {
	Rules    []Rule
	suffixes map[string]*Rule
	patterns []pattern
	nets     map[netip.Prefix]*Rule // by /24 and /48
	wide     []netip.Prefix
	asn      map[uint32]*Rule
}

var (
	keyForm  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	globForm = regexp.MustCompile(`^[a-z0-9*._-]+$`)
)

// Load reads the built-in rules, and before them those of a file, if one is given.
func Load(file string) (*Set, error) {
	var own []Rule
	if file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if own, err = parse(raw); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	rest, err := parse(builtin)
	if err != nil {
		return nil, err
	}
	return build(append(own, rest...))
}

func parse(raw []byte) ([]Rule, error) {
	var list []Rule
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&list); err != nil {
		return nil, err
	}
	return list, nil
}

func build(list []Rule) (*Set, error) {
	s := &Set{Rules: list, suffixes: map[string]*Rule{}, nets: map[netip.Prefix]*Rule{}, asn: map[uint32]*Rule{}}
	first := map[string]*Rule{}
	var errs []error
	for i := range list {
		r := &list[i]
		if !keyForm.MatchString(r.Key) || strings.HasPrefix(r.Key, "as-") || r.Name == "" || (r.Kind != Service && r.Kind != Operator) {
			errs = append(errs, fmt.Errorf("entry %d (%.40q): key, name or kind", i+1, r.Key))
			continue
		}
		if f := first[r.Key]; f != nil {
			r.Name, r.Kind = f.Name, f.Kind // the own file may rename a service and add to it
		} else {
			first[r.Key] = r
		}
		for _, n := range r.Names {
			if n = strings.ToLower(n); strings.Contains(n, "*") {
				if !globForm.MatchString(n) {
					errs = append(errs, fmt.Errorf("%s: pattern %.60q", r.Key, n))
				}
				s.patterns = append(s.patterns, pattern{n, r})
			} else if !wire.ValidHost(n) {
				errs = append(errs, fmt.Errorf("%s: name %.60q", r.Key, n))
			} else if s.suffixes[n] == nil {
				s.suffixes[n] = r
			}
		}
		for _, n := range r.Nets {
			p, err := netip.ParsePrefix(n)
			if err != nil || p != p.Masked() || p.Bits() > wire.Bits(p.Addr()) {
				errs = append(errs, fmt.Errorf("%s: network %.60q must be a /24 (IPv6: /48) or larger", r.Key, n))
				continue
			}
			if s.nets[p] == nil {
				s.nets[p] = r
				s.wide = append(s.wide, p)
			}
		}
		for _, a := range r.ASN {
			if s.asn[a] == nil {
				s.asn[a] = r
			}
		}
	}
	slices.SortStableFunc(s.wide, func(a, b netip.Prefix) int { return b.Bits() - a.Bits() })
	// A pattern with more fixed letters says more.
	slices.SortStableFunc(s.patterns, func(a, b pattern) int { return len(b.glob) - len(a.glob) })
	return s, errors.Join(errs...)
}

// byName finds the rule for a host name: a pattern first, then the longest ending.
func (s *Set) byName(host string) *Rule {
	for _, p := range s.patterns {
		if ok, _ := path.Match(p.glob, host); ok {
			return p.rule
		}
	}
	for {
		if r := s.suffixes[host]; r != nil {
			return r
		}
		_, rest, ok := strings.Cut(host, ".")
		if !ok {
			return nil
		}
		host = rest
	}
}

func (s *Set) byNet(p netip.Prefix) *Rule {
	if r := s.nets[p]; r != nil {
		return r
	}
	for _, w := range s.wide {
		if w.Contains(p.Addr()) {
			return s.nets[w]
		}
	}
	return nil
}

func (r *Rule) dest(by string) Dest {
	return Dest{Kind: r.Kind, Key: r.Key, Name: r.Name, By: by, Shared: r.Shared, Resolver: r.Resolver}
}

// Resolve names a destination. net is a network in the form of the wire package, or wire.Many.
func (s *Set) Resolve(db *operators.DB, net, class string, hosts []string) Dest {
	if net == wire.Many {
		return Dest{Kind: Unknown, Key: "many", Name: "Sehr viele Ziele"}
	}
	p, err := netip.ParsePrefix(net)
	if err != nil {
		return Dest{Kind: Unknown, Key: "unknown", Name: "Unbekannt"}
	}
	op := s.operator(db, p)
	with := func(d Dest) Dest {
		d.Country, d.Operator, d.ASN = op.Country, op.Operator, op.ASN
		return d
	}
	if class == wire.NTP {
		return with(Dest{Kind: Service, Key: "ntp", Name: "Uhrzeit", By: ByPort, Shared: true})
	}
	var named *Rule
	for i, h := range hosts {
		r := s.byName(h)
		if r != nil && r.Kind != Service {
			r = nil
		}
		if i > 0 && r != named {
			op.By = ByAmbiguous
			return op
		}
		named = r
	}
	if named != nil {
		return with(named.dest(ByName))
	}
	if r := s.byNet(p); r != nil {
		return with(r.dest(ByNet))
	}
	if class == wire.DNS || class == wire.DoT {
		// Any server that is asked for names is a DNS server, whoever runs it.
		return with(Dest{Kind: Service, Key: "dns", Name: "Fremdes DNS", By: ByPort, Resolver: true})
	}
	return op
}

func (s *Set) operator(db *operators.DB, p netip.Prefix) Dest {
	e, ok := db.Lookup(p.Addr())
	if !ok {
		return Dest{Kind: Unknown, Key: "unknown", Name: "Unbekannt"}
	}
	d := Dest{Kind: Operator, Key: "as-" + strconv.FormatUint(uint64(e.ASN), 10), Name: e.Name, By: ByOperator}
	if r := s.asn[e.ASN]; r != nil {
		if d = r.dest(ByOperator); r.Kind == Service {
			d.By = ByASN
		}
	}
	d.Country, d.ASN, d.Operator = e.Country, e.ASN, d.Name
	return d
}
