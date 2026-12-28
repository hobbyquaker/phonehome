// Package store is the database: sums per device, destination and time, never a single connection.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/hobbyquaker/phonehome/internal/db"
	"github.com/hobbyquaker/phonehome/internal/wire"
)

// ErrNotFound: there is no such row.
var ErrNotFound = errors.New("not found")

// Store is the database access.
type Store struct {
	db   *sql.DB
	zone *time.Location
	max  int64
}

// New returns a store on an opened database.
func New(d *sql.DB) *Store { return &Store{db: d, zone: time.UTC} }

// Configure sets the time zone of the days, and the size the file may have.
func (s *Store) Configure(zone *time.Location, maxBytes int64) { s.zone, s.max = zone, maxBytes }

// DB returns the database, for the queries of the page.
func (s *Store) DB() *sql.DB { return s.db }

// Kinds of devices, in the order of the page. The level of a kind can be changed.
var Kinds = []struct {
	Key   string
	Level wire.Level
}{{"speaker", wire.Services}, {"tv", wire.Services}, {"player", wire.Services}, {"console", wire.Services}, {"appliance", wire.Services}, {"camera", wire.Services}, {"network", wire.Services}, {"thing", wire.Services},
	{"server", wire.Totals}, {"computer", wire.Totals}, {"phone", wire.Totals}, {"guest", wire.Off}, {"unknown", wire.Totals}}

// KnownKind reports whether k is one of Kinds.
func KnownKind(k string) bool {
	for _, x := range Kinds {
		if x.Key == k {
			return true
		}
	}
	return false
}

// Day is the number of the local day a time is in.
func (s *Store) Day(t time.Time) int64 {
	y, m, d := t.In(s.zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
}

// DayStart is when a day begins, at the clock of the house.
func (s *Store) DayStart(day int64) time.Time {
	y, m, d := time.Unix(day*86400, 0).UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, s.zone)
}

// Full reports whether an error means that the file has reached its limit, or the disk is full.
func Full(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff == sqlite3.SQLITE_FULL
}

// Setting reads a value into dst; without one dst stays as it is.
func (s *Store) Setting(ctx context.Context, key string, dst any) error {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), dst)
}

// SetSetting stores a value.
func (s *Store) SetSetting(ctx context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT DO UPDATE SET value = excluded.value`, key, string(raw))
	return err
}

// Said is what a device says about itself (mDNS).
type Said struct {
	Model    string
	SaidName string
	SaidKind string // from a service that only one kind of device offers
}

// Device is a row of devices.
type Device struct {
	ID    int64
	MAC   string
	Net   string
	IP    string
	Lease string
	Said
	Name      string
	Kind      string
	FirstSeen int64
	LastSeen  int64
}

// Devices returns all devices.
func (s *Store) Devices(ctx context.Context) ([]*Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, mac, net, ip, lease, model, said_name, said_kind, name, kind, first_seen, last_seen FROM devices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.ID, &d.MAC, &d.Net, &d.IP, &d.Lease, &d.Model, &d.SaidName, &d.SaidKind, &d.Name, &d.Kind, &d.FirstSeen, &d.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

// SetSaid stores what a device says about itself.
func (s *Store) SetSaid(ctx context.Context, id int64, x Said) error {
	_, err := s.db.ExecContext(ctx, `UPDATE devices SET model = ?, said_name = ?, said_kind = ? WHERE id = ?`, x.Model, x.SaidName, x.SaidKind, id)
	return err
}

// SetDevice stores the name and the kind chosen on the page.
func (s *Store) SetDevice(ctx context.Context, id int64, name, kind string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE devices SET name = ?, kind = ? WHERE id = ?`, name, kind, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) inTx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

var sumTables = []string{"sums5", "sums60", "sumsday"}

// Fold turns everything known about where a device sent something into one sum per time slot. It is what happens when a
// device becomes a person's: the past is not kept either.
func (s *Store) Fold(ctx context.Context, device int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, t := range sumTables {
			if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE fold AS SELECT slot, sum(up) AS up, sum(down) AS down, sum(conns) AS conns FROM `+t+` WHERE device = ? GROUP BY slot`, device); err != nil {
				return err
			}
			for _, q := range []string{`DELETE FROM ` + t + ` WHERE device = ?1`, `INSERT INTO ` + t + ` SELECT slot, ?1, 1, up, down, conns FROM fold`} {
				if _, err := tx.ExecContext(ctx, q, device); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `DROP TABLE fold`); err != nil {
				return err
			}
		}
		return forget(ctx, tx, device)
	})
}

func forget(ctx context.Context, tx *sql.Tx, device int64) error {
	for _, t := range []string{"hosts", "contacts", "unnamed", "events", "allowed"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t+` WHERE device = ?`, device); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM hostnames WHERE id NOT IN (SELECT host FROM hosts)`)
	return err
}

// Erase removes a device with everything about it.
func (s *Store) Erase(ctx context.Context, device int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, t := range sumTables {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+t+` WHERE device = ?`, device); err != nil {
				return err
			}
		}
		if err := forget(ctx, tx, device); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, device)
		return err
	})
}

// Keep says how long the sums stay.
type Keep struct {
	Five  time.Duration
	Hours time.Duration
	Hosts int // days
}

// DefaultKeep: 7 days in steps of five minutes, 90 days in hours, days for ever, host names for 30 days.
var DefaultKeep = Keep{Five: 7 * 24 * time.Hour, Hours: 90 * 24 * time.Hour, Hosts: 30}

// Size is the space in use inside the file, without pages that are free again.
func (s *Store) Size(ctx context.Context) (int64, error) {
	var pages, free int64
	err := errors.Join(s.db.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pages), s.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&free))
	return (pages - free) * db.PageSize, err
}

// Prune deletes what is older than keep allows. If the file is still more than nine tenths full, the oldest of the
// finest goes first, down to eight tenths. It returns a sentence for the log when that was necessary.
func (s *Store) Prune(ctx context.Context, now time.Time, keep Keep) (string, error) {
	day := s.Day(now)
	del := func(q string, args ...any) error {
		_, err := s.db.ExecContext(ctx, q, args...)
		return err
	}
	err := errors.Join(
		del(`DELETE FROM sums5 WHERE slot < ?`, now.Add(-keep.Five).Unix()/300),
		del(`DELETE FROM sums60 WHERE slot < ?`, now.Add(-keep.Hours).Unix()/3600),
		del(`DELETE FROM covered WHERE width = 60 AND slot < ?`, now.Add(-keep.Hours).Unix()/3600),
		del(`DELETE FROM hosts WHERE slot <= ?`, day-int64(keep.Hosts)),
		del(`DELETE FROM hostnames WHERE id NOT IN (SELECT host FROM hosts)`),
		del(`DELETE FROM unnamed WHERE last_seen < ?`, now.AddDate(0, 0, -7).Unix()),
		del(`DELETE FROM events WHERE last < ?`, now.AddDate(-1, 0, 0).Unix()),
		del(`DELETE FROM seen WHERE at < ?`, now.AddDate(0, 0, -30).Unix()))
	if err != nil || s.max == 0 {
		return "", err
	}
	size, err := s.Size(ctx)
	if err != nil || size <= s.max/10*9 {
		return "", err
	}
	before := size
	for _, step := range []struct {
		table string
		width int64 // slots per step
		keep  int64 // of the newest slots
	}{{"sums5", 288, 288}, {"hosts", 1, 7}, {"sums60", 24 * 7, 24 * 14}, {"sumsday", 30, 60}} {
		for size > s.max/10*8 {
			var low, high sql.NullInt64
			if err := s.db.QueryRowContext(ctx, `SELECT min(slot), max(slot) FROM `+step.table).Scan(&low, &high); err != nil {
				return "", err
			}
			if !low.Valid || low.Int64+step.keep >= high.Int64 {
				break
			}
			if err := del(`DELETE FROM `+step.table+` WHERE slot < ?`, min(low.Int64+step.width, high.Int64-step.keep+1)); err != nil {
				return "", err
			}
			if size, err = s.Size(ctx); err != nil {
				return "", err
			}
		}
	}
	return fmt.Sprintf("the database had %d MB of %d MB in use, the oldest details were deleted, now %d MB", before>>20, s.max>>20, size>>20), nil
}
