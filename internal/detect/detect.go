// Package detect recognises what kind of device something is, from its name in the DHCP lease and the manufacturer of its
// network card. Nothing is asked outside: the manufacturers come from the lists of the IEEE on this machine.
package detect

import (
	_ "embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/hobbyquaker/phonehome/internal/store"
)

//go:embed devices.yml
var builtin []byte

// Rule is one line of devices.yml.
type Rule struct {
	Kind    string   `yaml:"kind"`
	Brand   string   `yaml:"brand"`   // for devices without a name
	Names   []string `yaml:"names"`   // patterns for the whole name in the lease, lower case
	Models  []string `yaml:"models"`  // patterns for what the device says about itself, lower case
	Vendors []string `yaml:"vendors"` // beginnings of the manufacturer, lower case
}

// Result is what is known about a device. Kind is empty if nothing is certain enough.
type Result struct {
	Kind   string
	By     string // name | model | vendor
	Vendor string // as registered
	Brand  string
}

// Detector may be nil: then it recognises nothing.
type Detector struct {
	rules   []Rule
	vendors map[string]string // 6, 7 or 9 hexadecimal digits → manufacturer
}

// New reads the rules and, if dir is not empty, the lists oui.csv, mam.csv and oui36.csv in it (Debian: package ieee-data).
// Without the lists the names still work: the Detector is usable even if an error is returned with it.
func New(dir string, known func(kind string) bool) (*Detector, error) {
	d := &Detector{vendors: map[string]string{}}
	if err := yaml.Unmarshal(builtin, &d.rules); err != nil {
		return nil, fmt.Errorf("detect: devices.yml: %w", err)
	}
	for _, r := range d.rules {
		if r.Kind != "" && !known(r.Kind) {
			return nil, fmt.Errorf("detect: devices.yml: unknown kind %q", r.Kind)
		}
		for _, p := range slices.Concat(r.Names, r.Models) {
			if _, err := path.Match(p, ""); err != nil || p != strings.ToLower(p) {
				return nil, fmt.Errorf("detect: devices.yml: bad pattern %q", p)
			}
		}
	}
	if dir == "" {
		return d, nil
	}
	var errs []error
	for _, name := range []string{"oui.csv", "mam.csv", "oui36.csv"} {
		if err := d.read(filepath.Join(dir, name)); err != nil && (name == "oui.csv" || !errors.Is(err, fs.ErrNotExist)) {
			errs = append(errs, err)
		}
	}
	return d, errors.Join(errs...)
}

const maxVendors = 200_000

func (d *Detector) read(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("detect: %w", err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord, r.LazyQuotes, r.ReuseRecord = -1, true, true
	n := 0
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("detect: %s: %w", file, err)
		}
		if len(rec) < 3 || (len(rec[1]) != 6 && len(rec[1]) != 7 && len(rec[1]) != 9) || strings.Trim(rec[1], "0123456789ABCDEF") != "" {
			continue // the headline
		}
		if n++; len(d.vendors) >= maxVendors {
			break
		}
		name := strings.Join(strings.Fields(rec[2]), " ")
		if r := []rune(name); len(r) > 80 {
			name = string(r[:80])
		}
		d.vendors[strings.Clone(rec[1])] = strings.Clone(name)
	}
	if n == 0 {
		return fmt.Errorf("detect: %s: no manufacturers in it", file)
	}
	return nil
}

// Size is the number of manufacturer entries.
func (d *Detector) Size() int {
	if d == nil {
		return 0
	}
	return len(d.vendors)
}

// Vendor returns the manufacturer of a MAC address; the longest entry wins. Empty if it is made up or unknown.
func (d *Detector) Vendor(mac string) string {
	h := strings.ToUpper(strings.ReplaceAll(mac, ":", ""))
	if d == nil || len(h) != 12 || strings.ContainsRune("26AE", rune(h[1])) {
		return ""
	}
	for _, n := range []int{9, 7, 6} {
		if v := d.vendors[h[:n]]; v != "" && v != "Private" && v != "IEEE Registration Authority" {
			return v
		}
	}
	return ""
}

// Device looks at the names of people's devices first, so that nothing a device says about itself can make its owner's
// destinations visible; then at the model, the name,
// who built the network card, and last at the services it offers.
func (d *Detector) Device(mac, lease string, said store.Said) Result {
	if d == nil {
		return Result{}
	}
	res := Result{Vendor: d.Vendor(mac)}
	name, vendor := strings.ToLower(lease), strings.ToLower(res.Vendor)
	for _, r := range d.rules {
		if vendor != "" && res.Brand == "" {
			for _, v := range r.Vendors {
				if strings.HasPrefix(vendor, v) {
					res.Brand = r.Brand
				}
			}
		}
	}
	match := func(by, text string, only func(kind string) bool, patterns func(Rule) []string) bool {
		for _, r := range d.rules {
			for _, p := range patterns(r) {
				if ok, _ := path.Match(p, text); ok && text != "" && only(r.Kind) {
					res.Kind, res.By = r.Kind, by
					return true
				}
			}
		}
		return false
	}
	person := func(k string) bool { return k == "phone" || k == "computer" }
	names, all := func(r Rule) []string { return r.Names }, func(string) bool { return true }
	if match("name", name, person, names) || match("name", strings.ToLower(said.SaidName), person, names) || match("model", strings.ToLower(said.Model), all, func(r Rule) []string { return r.Models }) || match("name", name, all, names) {
		return res
	}
	for _, r := range d.rules {
		for _, v := range r.Vendors {
			if vendor != "" && r.Kind != "" && strings.HasPrefix(vendor, v) {
				res.Kind, res.By = r.Kind, "vendor"
				return res
			}
		}
	}
	if said.SaidKind != "" {
		res.Kind, res.By = said.SaidKind, "service"
	}
	return res
}
