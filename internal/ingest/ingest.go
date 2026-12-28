// Package ingest takes the reports of the feeder, gives devices and destinations a name, adds the sums to the database
// and notices what is unusual.
package ingest

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hobbyquaker/phonehome/internal/detect"
	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/mdns"
	"github.com/hobbyquaker/phonehome/internal/netbox"
	"github.com/hobbyquaker/phonehome/internal/notify"
	"github.com/hobbyquaker/phonehome/internal/operators"
	"github.com/hobbyquaker/phonehome/internal/rules"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// Options are the fixed settings.
type Options struct {
	Keep         store.Keep
	LearningDays int
	NetKinds     map[string]string // network → kind of its devices
	RoleKinds    map[string]string // NetBox role in lower case → kind
	Detect       *detect.Detector  // may be nil
	BaseURL      string
	Zone         *time.Location
	Now          func() time.Time // nil: the clock
}

// Info is a device with everything that follows from the settings.
type Info struct {
	store.Device
	Title              string // what it is called on the page
	From               string // where the title comes from: page, netbox, mdns, dhcp, vendor, mac
	Kind               string
	Auto               bool   // the kind was not chosen on the page
	KindBy             string // what an automatic kind comes from: guest, netbox, model, name, vendor, service, random, network; empty: nothing known
	Vendor             string // manufacturer of the network card
	Role               string
	Link               string // to NetBox
	Hardware, Location string // from NetBox
	DNS                string // name in the DNS of the house
	Level              wire.Level
	Random             bool // a made-up MAC address, as phones use them
}

// TitleIn is the title in a language: only one the program made up itself has words in it.
func (x *Info) TitleIn(l lang.Code) string {
	if x.From == "mac" {
		return l.Device(x.Title)
	}
	return x.Title
}

// RuleSet says which findings are worth a message, and the threshold of "much more than usual".
type RuleSet struct {
	Notify       map[string]bool `json:"notify"`
	UploadFactor int             `json:"upload_factor"`
	UploadMinMB  int             `json:"upload_min_mb"`
}

// FeederState is what the page shows about the feeder.
type FeederState struct {
	At     int64       `json:"at"` // when the last report came, by our clock
	Status wire.Status `json:"status"`
	// Clock: the time of the report was so far off that ours was used.
	Clock bool `json:"clock"`
}

// Service is the only writer of sums.
type Service struct {
	store *store.Store
	rules *rules.Set
	ops   *operators.DB
	nb    *netbox.Service   // may be nil
	roles map[string]string // NetBox role in lower case → kind
	msgs  *notify.Service
	log   *slog.Logger
	opt   Options
	// Changed is called after a report was stored ("data") and after a finding ("events").
	Changed func(string)

	mu       sync.Mutex
	devices  map[string]*store.Device
	info     map[string]*Info
	dests    map[string]int64
	hostIDs  map[string]int64
	perDay   map[[2]int64]map[int64]bool // host names of a device today
	levels   map[string]wire.Level       // per kind
	names    map[string]string           // MAC → name in the DNS
	ruleSet  RuleSet
	learning int64           // Unix time of the end; 0: not begun
	unseen   map[string]bool // devices that are off and were never stored
	feeder   FeederState
	pruned   time.Time
	netboxAt time.Time
}

// DefaultRules: few messages. New destinations are only listed.
var DefaultRules = RuleSet{Notify: map[string]bool{RuleNewDevice: true, RuleUpload: true, RuleForeignDNS: false, RuleNewDest: false}, UploadFactor: 10, UploadMinMB: 200}

// New reads what is known so far.
func New(ctx context.Context, st *store.Store, rs *rules.Set, ops *operators.DB, nb *netbox.Service, msgs *notify.Service, log *slog.Logger, opt Options) (*Service, error) {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	s := &Service{store: st, rules: rs, ops: ops, nb: nb, msgs: msgs, log: log, opt: opt, roles: opt.RoleKinds, Changed: func(string) {}, dests: map[string]int64{"": 1},
		hostIDs: map[string]int64{}, perDay: map[[2]int64]map[int64]bool{}, levels: map[string]wire.Level{}, unseen: map[string]bool{}}
	for _, k := range store.Kinds {
		s.levels[k.Key] = k.Level
	}
	saved := map[string]string{}
	s.ruleSet = DefaultRules
	s.ruleSet.Notify = map[string]bool{}
	for k, v := range DefaultRules.Notify {
		s.ruleSet.Notify[k] = v
	}
	if err := errors.Join(st.Setting(ctx, "levels", &saved), st.Setting(ctx, "rules", &s.ruleSet), st.Setting(ctx, "learning_until", &s.learning), st.Setting(ctx, "feeder", &s.feeder)); err != nil {
		return nil, err
	}
	for k, v := range saved {
		if l, err := wire.ParseLevel(v); err == nil && store.KnownKind(k) {
			s.levels[k] = l
		}
	}
	return s, errors.Join(s.reload(ctx), s.reviewForeignDNS(ctx))
}

func (s *Service) reload(ctx context.Context) error {
	list, err := s.store.Devices(ctx)
	if err != nil {
		return err
	}
	s.devices = map[string]*store.Device{}
	for _, d := range list {
		s.devices[d.MAC] = d
	}
	s.describe()
	return nil
}

// Random reports whether a MAC address was made up by the device.
func Random(mac string) bool { return len(mac) > 1 && strings.ContainsRune("26ae", rune(mac[1])) }

// describe works out name, kind and level of every device.
func (s *Service) describe() {
	var entries []netbox.Entry
	if s.nb != nil {
		entries, s.netboxAt, _ = s.nb.Entries()
		s.roles = s.nb.Roles()
	}
	s.info = s.infos(entries)
}

func (s *Service) infos(entries []netbox.Entry) map[string]*Info {
	byMAC, byIP := map[string]*netbox.Entry{}, map[string]*netbox.Entry{}
	for i := range entries {
		e := &entries[i]
		for _, m := range e.MACs {
			byMAC[m] = e
		}
		if e.IP != "" && len(e.MACs) == 0 {
			byIP[e.IP] = e
		}
	}
	info := make(map[string]*Info, len(s.devices))
	for mac, d := range s.devices {
		e := byMAC[mac]
		if e == nil && d.IP != "" {
			e = byIP[d.IP]
		}
		info[mac] = s.infoOf(d, e)
	}
	return info
}

// rank orders the levels by how much is stored.
func rank(l wire.Level) int {
	return map[wire.Level]int{wire.Off: 0, wire.Totals: 1, wire.Services: 2}[l]
}

// Loses says of how many devices less would be stored if NetBox said this instead: their details would be deleted.
func (s *Service) Loses(entries []netbox.Entry, roles map[string]string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func(now map[string]string) { s.roles = now }(s.roles)
	s.roles = roles
	n := 0
	for mac, x := range s.infos(entries) {
		if was := s.info[mac]; was != nil && rank(x.Level) < rank(was.Level) {
			n++
		}
	}
	return n
}

// Renew takes over what NetBox says after its settings have changed.
func (s *Service) Renew(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.unseen)
	return s.adapt(ctx)
}

func (s *Service) infoOf(d *store.Device, e *netbox.Entry) *Info {
	found := s.opt.Detect.Device(d.MAC, d.Lease, d.Said)
	x := &Info{Device: *d, Kind: d.Kind, Auto: d.Kind == "", Random: Random(d.MAC), Vendor: found.Vendor}
	x.DNS = s.names[d.MAC]
	if e != nil {
		x.Role, x.Link, x.Hardware, x.Location = e.Role, e.Link, e.Hardware, e.Location
	}
	switch {
	case d.Name != "":
		x.Title, x.From = d.Name, "page"
	case e != nil:
		x.Title, x.From = e.Name, "netbox"
	case d.SaidName != "":
		x.Title, x.From = d.SaidName, "mdns"
	case d.Lease != "":
		x.Title, x.From = d.Lease, "dhcp"
	case found.Brand != "":
		x.Title, x.From = found.Brand+" …"+d.MAC[9:], "vendor"
	default:
		x.Title, x.From = lang.UnknownDevice("…"+d.MAC[12:]), "mac"
	}
	if x.Auto {
		switch {
		case s.opt.NetKinds[d.Net] == "guest":
			x.Kind, x.KindBy = "guest", "guest"
		case e != nil && s.roles[strings.ToLower(e.Role)] != "":
			x.Kind, x.KindBy = s.roles[strings.ToLower(e.Role)], "netbox"
		case e != nil && e.Kind == "vm": // a virtual machine or container, whatever its role is called
			x.Kind, x.KindBy = "server", "netbox"
		case found.Kind != "":
			x.Kind, x.KindBy = found.Kind, found.By
		case x.Random && d.Lease == "":
			x.Kind, x.KindBy = "phone", "random"
		case x.Random: // a phone or a container: never by its network, that could record a person
			x.Kind = "unknown"
		case s.opt.NetKinds[d.Net] != "":
			x.Kind, x.KindBy = s.opt.NetKinds[d.Net], "network"
		default:
			x.Kind = "unknown"
		}
	}
	x.Level = s.levels[x.Kind]
	return x
}

// Devices returns a copy of all devices with their descriptions.
func (s *Service) Devices() []Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Info, 0, len(s.info))
	for _, x := range s.info {
		out = append(out, *x)
	}
	slices.SortFunc(out, func(a, b Info) int { return int(a.ID - b.ID) })
	return out
}

func (s *Service) byID(id int64) *Info {
	for _, x := range s.info {
		if x.ID == id {
			return x
		}
	}
	return nil
}

// Status returns the state of the feeder and the end of the learning phase (0: it has not begun).
func (s *Service) Status() (FeederState, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.feeder, s.learning
}

// Settings returns a copy of what can be changed on the page.
func (s *Service) Settings() (map[string]wire.Level, RuleSet) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, r := map[string]wire.Level{}, s.ruleSet
	for k, v := range s.levels {
		l[k] = v
	}
	r.Notify = map[string]bool{}
	for k, v := range s.ruleSet.Notify {
		r.Notify[k] = v
	}
	return l, r
}

// adapt describes the devices anew and deletes the details of those that may no longer have any.
func (s *Service) adapt(ctx context.Context) error {
	old := s.info
	s.describe()
	clear(s.perDay)
	for mac, x := range s.info {
		was := old[mac]
		if was == nil || was.Level == x.Level || x.Level == wire.Services {
			continue
		}
		var err error
		if x.Level == wire.Off {
			err = s.store.Erase(ctx, x.ID)
		} else {
			err = s.store.Fold(ctx, x.ID)
		}
		if err != nil {
			return err
		}
	}
	clear(s.hostIDs)
	return s.reload(ctx)
}

// SetLevels changes how closely kinds of devices are looked at. Details that are no longer allowed are deleted.
func (s *Service) SetLevels(ctx context.Context, levels map[string]wire.Level) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	save := map[string]string{}
	for k, l := range levels {
		if store.KnownKind(k) {
			s.levels[k] = l
		}
	}
	for k, l := range s.levels {
		save[k] = l.String()
	}
	clear(s.unseen)
	return errors.Join(s.store.SetSetting(ctx, "levels", save), s.adapt(ctx))
}

// SetRules changes thresholds and messages.
func (s *Service) SetRules(ctx context.Context, r RuleSet) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ruleSet = r
	return s.store.SetSetting(ctx, "rules", r)
}

// SetDevice changes name and kind of a device.
func (s *Service) SetDevice(ctx context.Context, id int64, name, kind string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.byID(id)
	if x == nil {
		return store.ErrNotFound
	}
	if err := s.store.SetDevice(ctx, id, name, kind); err != nil {
		return err
	}
	d := s.devices[x.MAC]
	d.Name, d.Kind = name, kind
	return s.adapt(ctx)
}

// SetSaid takes what devices say about themselves. Only what is new changes anything: a device that is silent, or does not say one of the things
// any more, keeps it.
func (s *Service) SetSaid(ctx context.Context, seen []mdns.Seen) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	day := s.opt.Now().Add(-24 * time.Hour).Unix()
	said := map[*store.Device]store.Said{}
	// One device answers for several services: the first word counts, the most exact service comes first.
	for _, x := range slices.SortedStableFunc(slices.Values(seen), func(a, b mdns.Seen) int { return a.Rank - b.Rank }) {
		d := s.devices[x.MAC]
		for _, other := range s.devices {
			// An address is only good for a device that was there lately: it may belong to another one by now.
			if d == nil && other.IP != "" && other.IP == x.IP.String() && other.LastSeen >= day {
				d = other
			}
		}
		if d != nil {
			now := said[d]
			said[d] = store.Said{Model: cmp.Or(now.Model, x.Model), SaidName: cmp.Or(now.SaidName, x.Name), SaidKind: cmp.Or(now.SaidKind, x.Kind)}
		}
	}
	changed := false
	for d, x := range said {
		x = store.Said{Model: cmp.Or(x.Model, d.Model), SaidName: cmp.Or(x.SaidName, d.SaidName), SaidKind: cmp.Or(x.SaidKind, d.SaidKind)}
		if x == d.Said {
			continue
		}
		if err := s.store.SetSaid(ctx, d.ID, x); err != nil {
			return err
		}
		d.Said, changed = x, true
	}
	if !changed {
		return nil
	}
	return s.adapt(ctx)
}

// SetNames takes the names of devices in the DNS, by MAC address. Empty: it has none. Devices not in it keep theirs.
func (s *Service) SetNames(names map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.names == nil {
		s.names = map[string]string{}
	}
	for mac, name := range names {
		if name == "" {
			delete(s.names, mac)
		} else {
			s.names[mac] = name
		}
	}
	for mac, x := range s.info {
		x.DNS = s.names[mac]
	}
}

// Forget deletes a device and everything about it. If it is still there, it comes back as a new one.
func (s *Service) Forget(ctx context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID(id) == nil {
		return store.ErrNotFound
	}
	clear(s.perDay)
	clear(s.hostIDs)
	return errors.Join(s.store.Erase(ctx, id), s.reload(ctx))
}

// EndLearning ends the learning phase now.
func (s *Service) EndLearning(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.learning = s.opt.Now().Unix()
	return s.store.SetSetting(ctx, "learning_until", s.learning)
}

const (
	early = 48 * time.Hour   // older reports are given today's time: the clock of the router must be wrong
	late  = 10 * time.Minute // the same for the future
	// MaxHostsPerDay is the number of host names kept per device and day; the rest is "further ones".
	MaxHostsPerDay = 100
	maxUnseen      = 2000
)

type key struct{ device, dest int64 }
type sum struct {
	up, down uint64
	conns    uint64
}

func (a sum) plus(r *wire.Row) sum {
	return sum{a.up + r.Up, a.down + r.Down, a.conns + uint64(r.Conns)}
}

type contact struct {
	info    *Info
	dest    rules.Dest
	id      int64
	up      uint64
	net     string
	hosts   []string
	class   string
	isNew   bool // never seen before
	silent  bool // nothing came back
	country bool // only the country is new
}

// Apply stores a report and returns how closely every device may be looked at. When it returns an error nothing of the
// report is stored, and the feeder sends it again.
func (s *Service) Apply(ctx context.Context, r *wire.Report) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nb != nil {
		if _, at, _ := s.nb.Entries(); at.After(s.netboxAt) {
			if err := s.adapt(ctx); err != nil {
				return nil, err
			}
		}
	}
	now := s.opt.Now()
	found, err := s.apply(ctx, r, now)
	if store.Full(err) {
		what, perr := s.store.Prune(ctx, now, s.opt.Keep)
		s.log.Warn("the database is full", "result", what, "err", perr)
		found, err = s.apply(ctx, r, now)
	}
	if err != nil {
		// What was put into the maps is not in the database.
		clear(s.hostIDs)
		clear(s.perDay)
		clear(s.dests)
		s.dests[""] = 1
		return nil, errors.Join(err, s.reload(ctx))
	}
	s.Changed("data")
	if found {
		s.Changed("events")
	}
	if now.Sub(s.pruned) > time.Hour || now.Before(s.pruned) {
		what, err := s.store.Prune(ctx, now, s.opt.Keep)
		if s.pruned = now; err != nil {
			s.log.Error("cleaning up", "err", err)
		} else if what != "" {
			s.log.Warn(what)
		}
		clear(s.hostIDs)
		clear(s.perDay)
	}
	return s.reply(), nil
}

func (s *Service) reply() map[string]string {
	out := map[string]string{}
	for mac := range s.unseen {
		out[mac] = wire.Off.String()
	}
	for mac, x := range s.info {
		if x.Level != wire.Totals {
			out[mac] = x.Level.String()
		}
	}
	return out
}

func (s *Service) apply(ctx context.Context, r *wire.Report, now time.Time) (found bool, err error) {
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	var last uint64
	if err := tx.QueryRowContext(ctx, `SELECT seq FROM seen WHERE run = ?`, r.Run).Scan(&last); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if r.Seq <= last {
		return false, nil // our answer got lost, the report did not
	}
	exec := func(q string, args ...any) error {
		if err == nil {
			_, err = tx.ExecContext(ctx, q, args...)
		}
		return err
	}
	exec(`INSERT INTO seen (run, seq, at) VALUES (?1, ?2, ?3) ON CONFLICT DO UPDATE SET seq = ?2, at = ?3`, r.Run, r.Seq, now.Unix()) //nolint:errcheck

	to := time.Unix(r.To, 0)
	length := min(time.Duration(r.To-r.From)*time.Second, 24*time.Hour)
	state := FeederState{At: now.Unix(), Status: r.Status}
	if to.After(now.Add(late)) || to.Before(now.Add(-early)) {
		to, state.Clock = now, true
	}
	mid := to.Add(-length / 2)
	five, hour, day := mid.Unix()/300, mid.Unix()/3600, s.store.Day(mid)
	if s.learning == 0 {
		s.learning = now.AddDate(0, 0, s.opt.LearningDays).Unix()
		if raw, err := json.Marshal(s.learning); err == nil {
			exec(`INSERT INTO settings (key, value) VALUES ('learning_until', ?) ON CONFLICT DO NOTHING`, string(raw)) //nolint:errcheck
		}
	}
	if r.Status.Acct && r.Status.Skipped == 0 && r.Status.Failed == 0 {
		for _, w := range [][2]int64{{60, hour}, {1440, day}} {
			exec(`INSERT INTO covered (width, slot, seconds) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET seconds = seconds + excluded.seconds`, w[0], w[1], int64(length.Seconds())) //nolint:errcheck
		}
	}
	if err != nil {
		return false, err
	}

	w := &watcher{s: s, tx: tx, now: now, at: mid.Unix(), hour: hour, day: day}
	list := make([]*Info, len(r.Devices)) // nil: off
	for i, d := range r.Devices {
		x, isNew, err := s.device(ctx, tx, d, to.Unix())
		if err != nil {
			return false, err
		}
		list[i] = x
		if isNew && x != nil {
			if err := w.newDevice(ctx, x); err != nil {
				return false, err
			}
		}
	}
	sums, hosts, contacts := map[key]sum{}, map[key]map[string]sum{}, map[string]*contact{}
	asked := map[string]*contact{} // DNS servers outside, by protocol
	for i := range r.Rows {
		row := &r.Rows[i]
		x := list[row.Dev]
		if x == nil {
			continue
		}
		if x.Level != wire.Services || row.Net == "" {
			k := key{x.ID, 1}
			sums[k] = sums[k].plus(row)
			continue
		}
		d := s.rules.Resolve(s.ops, row.Net, row.Class, row.Hosts)
		id, err := s.dest(ctx, tx, d)
		if err != nil {
			return false, err
		}
		k := key{x.ID, id}
		sums[k] = sums[k].plus(row)
		name := strings.Join(row.Hosts, "|")
		if name != "" {
			if hosts[k] == nil {
				hosts[k] = map[string]sum{}
			}
			hosts[k][name] = hosts[k][name].plus(row)
		}
		ck := fmt.Sprint(x.ID, id, d.Country)
		if c := contacts[ck]; c == nil {
			contacts[ck] = &contact{info: x, dest: d, id: id, up: row.Up, net: row.Net, hosts: row.Hosts, class: row.Class}
		} else {
			c.up += row.Up
		}
		if foreignDNS(d, row.Class) {
			ck += fmt.Sprint(" ", row.Class, " ", dnsKey(d))
			if asked[ck] == nil {
				asked[ck] = &contact{info: x, dest: d, id: id, net: row.Net, hosts: row.Hosts, class: row.Class, silent: true}
			}
			asked[ck].up += row.Up
			asked[ck].silent = asked[ck].silent && row.Down == 0
		}
		if d.Kind == rules.Unknown && d.Key != "many" {
			exec(`INSERT INTO unnamed (device, net, class, host, up, down, first_seen, last_seen) VALUES (?1,?2,?3,?4,?5,?6,?7,?7)
				ON CONFLICT DO UPDATE SET up = up + ?5, down = down + ?6, last_seen = ?7, host = CASE WHEN ?4 = '' THEN host ELSE ?4 END`,
				x.ID, row.Net, row.Class, name, int64(row.Up), int64(row.Down), to.Unix()) //nolint:errcheck
		}
	}
	for _, t := range []struct {
		table string
		slot  int64
	}{{"sums5", five}, {"sums60", hour}, {"sumsday", day}} {
		if err != nil {
			return false, err
		}
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO `+t.table+` (slot, device, dest, up, down, conns) VALUES (?,?,?,?,?,?)
			ON CONFLICT DO UPDATE SET up = up + excluded.up, down = down + excluded.down, conns = conns + excluded.conns`)
		if err != nil {
			return false, err
		}
		for k, v := range sums {
			if _, err := stmt.ExecContext(ctx, t.slot, k.device, k.dest, int64(v.up), int64(v.down), int64(v.conns)); err != nil {
				stmt.Close()
				return false, err
			}
		}
		stmt.Close()
	}
	for k, names := range hosts {
		for name, v := range names {
			id, err := s.host(ctx, tx, day, k.device, name)
			if err != nil {
				return false, err
			}
			exec(`INSERT INTO hosts (slot, device, dest, host, up, down, conns) VALUES (?,?,?,?,?,?,?)
				ON CONFLICT DO UPDATE SET up = up + excluded.up, down = down + excluded.down, conns = conns + excluded.conns`,
				day, k.device, k.dest, id, int64(v.up), int64(v.down), int64(v.conns)) //nolint:errcheck
		}
	}
	if err != nil {
		return false, err
	}
	for _, c := range contacts {
		if err := s.contact(ctx, tx, c, to.Unix()); err != nil {
			return false, err
		}
		if err := w.contact(ctx, c); err != nil {
			return false, err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(asked)) {
		if err := w.foreignDNS(ctx, asked[k]); err != nil {
			return false, err
		}
	}
	up := map[*Info]uint64{}
	for _, x := range list {
		if x != nil && x.Level == wire.Services {
			up[x] = 0
		}
	}
	for k, v := range sums {
		for x := range up {
			if x.ID == k.device {
				up[x] += v.up
			}
		}
	}
	for x, n := range up {
		if n > 0 {
			if err := w.upload(ctx, x); err != nil {
				return false, err
			}
		}
	}
	raw, _ := json.Marshal(state)
	exec(`INSERT INTO settings (key, value) VALUES ('feeder', ?) ON CONFLICT DO UPDATE SET value = excluded.value`, string(raw)) //nolint:errcheck
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	s.feeder = state
	for _, m := range w.messages {
		s.msgs.Add(m)
	}
	return w.found, nil
}

// device finds or adds a device. One that is off gets neither a row nor an answer.
func (s *Service) device(ctx context.Context, tx *sql.Tx, d wire.Device, at int64) (*Info, bool, error) {
	old := s.devices[d.MAC]
	if old == nil {
		n := &store.Device{MAC: d.MAC, Net: d.Net, IP: d.IP, Lease: d.Name, FirstSeen: at, LastSeen: at}
		x := s.infoOf(n, nil)
		if x.Level == wire.Off {
			if len(s.unseen) < maxUnseen {
				s.unseen[d.MAC] = true
			}
			return nil, false, nil
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO devices (mac, net, ip, lease, first_seen, last_seen) VALUES (?,?,?,?,?,?)`, n.MAC, n.Net, n.IP, n.Lease, at, at)
		if err != nil {
			return nil, false, err
		}
		if n.ID, err = res.LastInsertId(); err != nil {
			return nil, false, err
		}
		s.devices[d.MAC] = n
		s.describe()
		if x = s.info[d.MAC]; x.Level == wire.Off { // NetBox knows better
			_, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, n.ID)
			delete(s.devices, d.MAC)
			delete(s.info, d.MAC)
			s.unseen[d.MAC] = true
			return nil, false, err
		}
		return x, true, nil
	}
	x := s.info[d.MAC]
	if x.Level == wire.Off {
		return nil, false, nil
	}
	lease, ip := d.Name, d.IP
	if lease == "" {
		lease = old.Lease
	}
	if ip == "" {
		ip = old.IP
	}
	changed := old.Net != d.Net || old.IP != ip || old.Lease != lease
	if !changed && at-old.LastSeen < 300 {
		return x, false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET net = ?, ip = ?, lease = ?, last_seen = max(last_seen, ?) WHERE id = ?`, d.Net, ip, lease, at, old.ID); err != nil {
		return nil, false, err
	}
	old.Net, old.IP, old.Lease, old.LastSeen = d.Net, ip, lease, max(old.LastSeen, at)
	x.LastSeen = old.LastSeen
	if changed {
		level := x.Level
		s.describe()
		if x = s.info[d.MAC]; x.Level != level && x.Level != wire.Services {
			x.Level = wire.Totals // the past is folded by the next change of settings, the present at once
		}
	}
	return x, false, nil
}

func (s *Service) dest(ctx context.Context, tx *sql.Tx, d rules.Dest) (int64, error) {
	if id, ok := s.dests[d.Key]; ok {
		return id, nil
	}
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO dests (key, kind, name, resolver) VALUES (?,?,?,?)
		ON CONFLICT (key) DO UPDATE SET kind = excluded.kind, name = excluded.name, resolver = excluded.resolver RETURNING id`, d.Key, d.Kind, d.Name, d.Resolver).Scan(&id)
	if err == nil {
		s.dests[d.Key] = id
	}
	return id, err
}

// host gives a name a number. Beyond the daily limit of a device it is the empty name.
func (s *Service) host(ctx context.Context, tx *sql.Tx, day, device int64, name string) (int64, error) {
	k := [2]int64{day, device}
	today := s.perDay[k]
	if today == nil {
		today = map[int64]bool{}
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT host FROM hosts WHERE slot = ? AND device = ?`, day, device)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return 0, err
			}
			today[id] = true
		}
		if err := rows.Err(); err != nil {
			return 0, err
		}
		s.perDay[k] = today
	}
	id, known := s.hostIDs[name]
	if (!known || !today[id]) && len(today) >= MaxHostsPerDay {
		if !known {
			err := tx.QueryRowContext(ctx, `SELECT id FROM hostnames WHERE name = ?`, name).Scan(&id)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return 0, err
			}
		}
		if !today[id] {
			name = ""
			id, known = s.hostIDs[name]
		}
	}
	if !known {
		if err := tx.QueryRowContext(ctx, `INSERT INTO hostnames (name) VALUES (?) ON CONFLICT (name) DO UPDATE SET name = name RETURNING id`, name).Scan(&id); err != nil {
			return 0, err
		}
		s.hostIDs[name] = id
	}
	today[id] = true
	return id, nil
}

// contact remembers that a thing has talked to somebody, and finds out whether that is new.
func (s *Service) contact(ctx context.Context, tx *sql.Tx, c *contact, at int64) error {
	country := c.dest.Country
	if c.dest.Shared || c.dest.Kind == rules.Unknown {
		country = ""
	}
	var before, same int
	if err := tx.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN country = ? THEN 1 END) FROM contacts WHERE device = ? AND dest = ?`, country, c.info.ID, c.id).Scan(&before, &same); err != nil {
		return err
	}
	c.isNew, c.country = before == 0, before > 0 && same == 0 && country != ""
	// Without a name only the operator is left. When the thing already uses a service in that operator's network this is
	// most likely the same one: names are missing after a start of the feeder and after rounds it had to skip.
	if c.isNew && c.dest.Kind == rules.Operator && c.dest.Operator != "" && len(c.hosts) == 0 {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM contacts WHERE device = ? AND operator = ?`, c.info.ID, c.dest.Operator).Scan(&n); err != nil {
			return err
		}
		c.isNew = n == 0
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO contacts (device, dest, country, by, operator, first_seen, last_seen) VALUES (?1,?2,?3,?4,?5,?6,?6)
		ON CONFLICT DO UPDATE SET last_seen = ?6, by = ?4, operator = ?5`, c.info.ID, c.id, country, c.dest.By, c.dest.Operator, at)
	return err
}
