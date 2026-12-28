package ingest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/hobbyquaker/phonehome/internal/lang"
	"github.com/hobbyquaker/phonehome/internal/notify"
	"github.com/hobbyquaker/phonehome/internal/rules"
	"github.com/hobbyquaker/phonehome/internal/store"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// The rules.
const (
	RuleNewDevice  = "new_device"
	RuleNewDest    = "new_dest"
	RuleUpload     = "upload"
	RuleForeignDNS = "foreign_dns"
)

// Rules in the order of the page.
var Rules = []string{RuleNewDevice, RuleUpload, RuleForeignDNS, RuleNewDest}

const (
	deviceLearning = 7 * 24 * time.Hour // a new thing may get to know its servers first
	baseline       = 28                 // days that say what is usual
	minBaseline    = 3 * 24             // hours of history without which nothing is "more than usual"
	maxItems       = 20
	perDayAll      = 5 // messages; with one per device and day at most
)

// Item is a destination in a finding. Its network is named only here, and only for things.
type Item struct {
	Dest    string   `json:"dest"`
	Net     string   `json:"net,omitempty"`
	Hosts   []string `json:"hosts,omitempty"`
	Country string   `json:"country,omitempty"`
	Class   string   `json:"class,omitempty"`
	Up      uint64   `json:"up"`
	Known   bool     `json:"known,omitempty"` // only the country is new
	// Silent: a DNS server that never answered. Nobody can say whether it is blocked or an old address of the router at home.
	Silent bool `json:"silent,omitempty"`
}

// In returns the finding with its words in a language.
func (f Finding) In(l lang.Code) Finding {
	f.Top, f.Before, f.Items = l.Dest(f.Top), l.Dests(f.Before), slices.Clone(f.Items)
	for i := range f.Items {
		f.Items[i].Dest = l.Dest(f.Items[i].Dest)
	}
	return f
}

// Finding is the content of an event.
type Finding struct {
	Net    string `json:"net,omitempty"`
	Up     uint64 `json:"up,omitempty"`
	Usual  uint64 `json:"usual,omitempty"`
	Hour   int64  `json:"hour,omitempty"`
	Items  []Item `json:"items,omitempty"`
	Top    string `json:"top,omitempty"`    // where most of it went
	Before string `json:"before,omitempty"` // whom it knew until now
}

type watcher struct {
	s        *Service
	tx       *sql.Tx
	now      time.Time
	at       int64
	hour     int64
	day      int64
	messages []notify.Message
	found    bool
}

func (w *watcher) learning() bool { return w.at < w.s.learning }

// open returns the event of today for a device and a rule, if there is one.
func (w *watcher) open(ctx context.Context, x *Info, rule string, since int64) (id int64, f Finding, state string, err error) {
	var raw string
	err = w.tx.QueryRowContext(ctx, `SELECT id, data, state FROM events WHERE device = ? AND rule = ? AND at >= ? ORDER BY id DESC LIMIT 1`, x.ID, rule, since).Scan(&id, &raw, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, f, "", nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &f)
	}
	return id, f, state, err
}

func (w *watcher) update(ctx context.Context, id int64, f Finding) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	w.found = true
	_, err = w.tx.ExecContext(ctx, `UPDATE events SET data = ?, last = ? WHERE id = ?`, string(raw), w.at, id)
	return err
}

// add records an event and decides whether it is worth a message.
func (w *watcher) add(ctx context.Context, x *Info, rule string, f Finding) error {
	message, err := w.message(ctx, x, rule, f)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	w.found = true
	_, err = w.tx.ExecContext(ctx, `INSERT INTO events (rule, device, at, last, state, learning, message, data) VALUES (?,?,?,?,'open',?,?,?)`,
		rule, x.ID, w.at, w.at, w.learning(), message, string(raw))
	return err
}

// message puts a message into the queue, if the finding is worth one and there were not too many.
func (w *watcher) message(ctx context.Context, x *Info, rule string, f Finding) (string, error) {
	message := ""
	if !(rule == RuleForeignDNS && unanswered(f)) && !w.learning() && w.s.ruleSet.Notify[rule] && len(w.s.msgs.Channels) > 0 {
		var all, same int
		since := w.now.Add(-24 * time.Hour).Unix()
		if err := w.tx.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN device = ? THEN 1 END) FROM events WHERE message = 'sent' AND at > ?`, x.ID, since).Scan(&all, &same); err != nil {
			return "", err
		}
		if message = "sent"; same > 0 || all >= perDayAll {
			message = "held"
		} else {
			w.messages = append(w.messages, Message(w.s.msgs.Lang(), x, rule, f, w.s.opt.BaseURL))
		}
	}
	return message, nil
}

func (w *watcher) allowed(ctx context.Context, device int64, rule, key string) (bool, error) {
	var n int
	err := w.tx.QueryRowContext(ctx, `SELECT count(*) FROM allowed WHERE device = ? AND rule = ? AND key = ?`, device, rule, key).Scan(&n)
	return n > 0, err
}

// newDevice: while learning everything is new, and phones make up addresses all the time.
func (w *watcher) newDevice(ctx context.Context, x *Info) error {
	if w.learning() || x.Random {
		return nil
	}
	return w.add(ctx, x, RuleNewDevice, Finding{Net: x.Net})
}

func (w *watcher) contact(ctx context.Context, c *contact) error {
	if !c.isNew && !c.country || c.dest.Resolver || w.learning() || w.at-c.info.FirstSeen < int64(deviceLearning/time.Second) || c.dest.Key == "ntp" {
		return nil
	}
	item := Item{Dest: c.dest.Name, Net: c.net, Hosts: c.hosts, Country: c.dest.Country, Class: c.class, Up: c.up, Known: c.country}
	id, f, state, err := w.open(ctx, c.info, RuleNewDest, w.s.store.DayStart(w.day).Unix())
	if err != nil {
		return err
	}
	if id != 0 && state == "open" {
		if len(f.Items) < maxItems {
			f.Items = append(f.Items, item)
		}
		return w.update(ctx, id, f)
	}
	f = Finding{Items: []Item{item}}
	if !c.country {
		rows, err := w.tx.QueryContext(ctx, `SELECT d.name FROM contacts c JOIN dests d ON d.id = c.dest WHERE c.device = ? AND c.dest != ? GROUP BY d.id ORDER BY max(c.last_seen) DESC LIMIT 4`, c.info.ID, c.id)
		if err != nil {
			return err
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return err
			}
			names = append(names, n)
		}
		if len(names) > 0 && len(names) < 4 {
			f.Before = strings.Join(names, ", ")
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return w.add(ctx, c.info, RuleNewDest, f)
}

// foreignDNS: is this traffic a question to a DNS server outside? On the port of a web page it is most likely DNS over HTTPS. A ping is none:
// many devices ping the well-known addresses to see whether there is an internet.
func foreignDNS(d rules.Dest, class string) bool {
	return class == wire.DNS || class == wire.DoT || d.Resolver && class != wire.ICMP
}

// dnsKey is what "in order" is remembered by.
func dnsKey(d rules.Dest) string {
	if d.Key == "dns" {
		return "dns " + d.Operator
	}
	return d.Key
}

// silentKey: that nobody answers is in order. An answer later is something else.
const silentKey = " silent"

func unanswered(f Finding) bool {
	return !slices.ContainsFunc(f.Items, func(i Item) bool { return !i.Silent })
}

// foreignDNS: one event per device, until it is said to be in order; then only for another server.
func (w *watcher) foreignDNS(ctx context.Context, c *contact) error {
	key := dnsKey(c.dest)
	if ok, err := w.allowed(ctx, c.info.ID, RuleForeignDNS, key); ok || err != nil {
		return err
	}
	if c.silent {
		if ok, err := w.allowed(ctx, c.info.ID, RuleForeignDNS, key+silentKey); ok || err != nil {
			return err
		}
	}
	name := c.dest.Name
	if c.dest.Key == "dns" && c.dest.Operator != "" {
		name = lang.DNSAt(c.dest.Operator)
	}
	id, f, state, err := w.open(ctx, c.info, RuleForeignDNS, 0)
	if err != nil {
		return err
	}
	item := Item{Dest: name, Net: c.net, Hosts: c.hosts, Class: c.class, Up: c.up, Silent: c.silent}
	if id != 0 && state == "open" {
		before := unanswered(f)
		if i := slices.IndexFunc(f.Items, func(x Item) bool { return x.Dest == name && x.Class == c.class }); i >= 0 {
			f.Items[i].Up += c.up
			f.Items[i].Silent = f.Items[i].Silent && c.silent
		} else if len(f.Items) < maxItems {
			f.Items = append(f.Items, item)
		}
		if before && !unanswered(f) {
			message, err := w.message(ctx, c.info, RuleForeignDNS, f)
			if err != nil {
				return err
			}
			if _, err := w.tx.ExecContext(ctx, `UPDATE events SET message = ? WHERE id = ?`, message, id); err != nil {
				return err
			}
		}
		return w.update(ctx, id, f)
	}
	return w.add(ctx, c.info, RuleForeignDNS, Finding{Items: []Item{item}})
}

// itemKey finds the key of a destination in a finding of foreignDNS, without and with the operator.
func itemKey(ctx context.Context, tx *sql.Tx, i Item) (dest, key string, err error) {
	if op, isPort := lang.OperatorOfDNS(i.Dest); isPort {
		return "dns", "dns " + op, nil
	}
	if i.Dest == "Fremdes DNS" {
		return "dns", "dns ", nil
	}
	err = tx.QueryRowContext(ctx, `SELECT key FROM dests WHERE name = ? AND resolver = 1`, i.Dest).Scan(&key)
	return key, key, err
}

// reviewForeignDNS applies today's idea of foreignDNS to open findings of older versions: pings go, and what never got an answer is marked. Run
// again it changes nothing.
func (s *Service) reviewForeignDNS(ctx context.Context) error {
	open, err := s.Events(ctx, 0, -1)
	if err != nil {
		return err
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	for _, e := range open {
		if e.Rule != RuleForeignDNS || e.State != "open" {
			continue
		}
		var items []Item
		marked := 0
		for _, i := range e.Data.Items {
			if i.Class == wire.ICMP {
				continue
			}
			if !i.Silent {
				dest, _, err := itemKey(ctx, tx, i)
				var down sql.NullInt64 // no sums any more: nobody knows, it stays as it is
				if err == nil {
					err = tx.QueryRowContext(ctx, `SELECT sum(s.down) FROM sumsday s JOIN dests d ON d.id = s.dest WHERE s.device = ? AND d.key = ?`, e.Device, dest).Scan(&down)
				}
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if down.Valid && down.Int64 == 0 {
					i.Silent = true
					marked++
				}
			}
			items = append(items, i)
		}
		pings := len(e.Data.Items) - len(items)
		if pings == 0 && marked == 0 {
			continue
		}
		if len(items) == 0 {
			_, err = tx.ExecContext(ctx, `DELETE FROM events WHERE id = ?`, e.ID)
		} else {
			e.Data.Items = items
			raw, merr := json.Marshal(e.Data)
			if merr != nil {
				return merr
			}
			_, err = tx.ExecContext(ctx, `UPDATE events SET data = ? WHERE id = ?`, string(raw), e.ID)
		}
		if err != nil {
			return err
		}
		s.log.Info("a finding about DNS was looked at again", "event", e.ID, "device", e.Device, "pings_removed", pings, "without_answer", marked, "finding_removed", len(items) == 0)
	}
	return tx.Commit()
}

// upload compares the running hour with the highest hour of the last weeks.
func (w *watcher) upload(ctx context.Context, x *Info) error {
	var up int64
	if err := w.tx.QueryRowContext(ctx, `SELECT coalesce(sum(up), 0) FROM sums60 WHERE slot = ? AND device = ?`, w.hour, x.ID).Scan(&up); err != nil {
		return err
	}
	if up < int64(w.s.ruleSet.UploadMinMB)*1e6 {
		return nil
	}
	id, f, state, err := w.open(ctx, x, RuleUpload, w.s.store.DayStart(w.day).Unix())
	if err != nil {
		return err
	}
	if id != 0 {
		if state == "open" && (f.Hour != w.hour && f.Up < uint64(up) || f.Hour == w.hour) {
			f.Up, f.Hour = uint64(up), w.hour
			return w.update(ctx, id, f)
		}
		return nil
	}
	// Hours that stood out and were never said to be in order do not count as usual.
	var usual sql.NullInt64
	var hours int64
	err = w.tx.QueryRowContext(ctx, `SELECT max(s), count(*) FROM (SELECT slot, sum(up) AS s FROM sums60 WHERE slot >= ?1 AND slot < ?2 AND device = ?3 GROUP BY slot)
		WHERE slot NOT IN (SELECT json_extract(data, '$.hour') FROM events WHERE device = ?3 AND rule = 'upload' AND state = 'open')`,
		w.hour-baseline*24, w.hour, x.ID).Scan(&usual, &hours)
	if err != nil {
		return err
	}
	if w.at-x.FirstSeen < minBaseline*3600 || hours < 24 || up < usual.Int64*int64(w.s.ruleSet.UploadFactor) {
		return nil
	}
	f = Finding{Up: uint64(up), Usual: uint64(usual.Int64), Hour: w.hour}
	err = w.tx.QueryRowContext(ctx, `SELECT d.name FROM sums60 s JOIN dests d ON d.id = s.dest WHERE s.slot = ? AND s.device = ? ORDER BY s.up DESC LIMIT 1`, w.hour, x.ID).Scan(&f.Top)
	if err != nil {
		return err
	}
	return w.add(ctx, x, RuleUpload, f)
}

// Message puts a finding into words. The short text goes out of the house: it names no device and no destination.
func Message(l lang.Code, x *Info, rule string, f Finding, base string) notify.Message {
	m := notify.Message{Reason: rule, Short: l.T("Einzelheiten stehen in phonehome unter „Auffälliges“.")}
	device := x.TitleIn(l)
	names := func() string {
		var all []string
		for _, i := range f.Items {
			all = append(all, l.Dest(i.Dest))
		}
		return strings.Join(all, ", ")
	}
	var text string
	switch rule {
	case RuleNewDevice:
		m.Title = l.T("Neues Gerät im Netz")
		text = l.T("%s (%s) im Netz „%s“.", device, x.MAC, f.Net)
	case RuleUpload:
		m.Title = l.T("Ein Gerät sendet weit mehr als sonst")
		text = l.T("%s: %s in einer Stunde, vor allem an %s. Üblich sind höchstens %s in der Stunde.", device, l.Bytes(f.Up), l.Dest(f.Top), l.Bytes(f.Usual))
	case RuleForeignDNS:
		m.Title = l.T("Ein Gerät umgeht unser DNS")
		text = device + ": " + names() + "."
	case RuleNewDest:
		m.Title = l.T("Ein Gerät spricht mit einem neuen Ziel")
		text = device + ": " + names() + "."
	}
	m.Text = text + "\n\n" + base + "/#/events"
	return m
}

// Event is an event with its device.
type Event struct {
	ID       int64
	Rule     string
	Device   int64
	At, Last int64
	State    string
	Learning bool
	Message  string
	Data     Finding
}

// Events returns the events that ended after since, the newest first.
func (s *Service) Events(ctx context.Context, since int64, limit int) ([]Event, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, rule, device, at, last, state, learning, message, data FROM events WHERE last >= ? ORDER BY at DESC, id DESC LIMIT ?`, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var raw string
		if err := rows.Scan(&e.ID, &e.Rule, &e.Device, &e.At, &e.Last, &e.State, &e.Learning, &e.Message, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &e.Data); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Settle says that an event is in order, or takes that back.
func (s *Service) Settle(ctx context.Context, id int64, ok bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	var rule, raw string
	var device int64
	if err := tx.QueryRowContext(ctx, `SELECT rule, device, data FROM events WHERE id = ?`, id).Scan(&rule, &device, &raw); errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	} else if err != nil {
		return err
	}
	state := map[bool]string{true: "ok", false: "open"}[ok]
	if _, err := tx.ExecContext(ctx, `UPDATE events SET state = ? WHERE id = ?`, state, id); err != nil {
		return err
	}
	if rule == RuleForeignDNS {
		var f Finding
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			return err
		}
		for _, i := range f.Items {
			_, key, err := itemKey(ctx, tx, i)
			if err != nil {
				return err
			}
			if i.Silent {
				key += silentKey
			}
			q := `INSERT INTO allowed (device, rule, key) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`
			if !ok {
				q = `DELETE FROM allowed WHERE device = ? AND rule = ? AND key = ?`
			}
			if _, err := tx.ExecContext(ctx, q, device, rule, key); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Changed("events")
	return nil
}
