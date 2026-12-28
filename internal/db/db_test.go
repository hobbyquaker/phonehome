package db

import (
	"context"
	"path/filepath"
	"testing"
)

// The one kind for phones and computers became two: a choice made by hand and a stricter level must survive.
func TestPersonBecomesTwoKinds(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "x.db"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for levels, want := range map[string]string{
		`{"person":"off","tv":"totals"}`: `{"tv":"totals","phone":"off","computer":"off"}`,
		`{"tv":"totals"}`:                `{"tv":"totals"}`,
	} {
		for _, q := range []string{`DELETE FROM schema_migrations WHERE version = 3`, `DELETE FROM devices`, `DELETE FROM settings`,
			`INSERT INTO devices (mac, net, kind, first_seen, last_seen) VALUES ('00:00:5e:00:53:01', 'lan', 'person', 1, 1), ('00:00:5e:00:53:02', 'lan', 'tv', 1, 1)`,
			`INSERT INTO settings (key, value) VALUES ('levels', '` + levels + `'), ('learning_until', '5')`} {
			if _, err := d.Exec(q); err != nil {
				t.Fatal(q, err)
			}
		}
		if err := Migrate(ctx, d); err != nil {
			t.Fatal(err)
		}
		var kinds, got string
		if err := d.QueryRow(`SELECT group_concat(kind) FROM (SELECT kind FROM devices ORDER BY mac)`).Scan(&kinds); err != nil || kinds != "phone,tv" {
			t.Error(kinds, err)
		}
		if err := d.QueryRow(`SELECT value FROM settings WHERE key = 'levels'`).Scan(&got); err != nil || got != want {
			t.Error(got, err)
		}
	}
}
