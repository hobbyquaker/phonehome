CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	subject    TEXT NOT NULL,
	username   TEXT NOT NULL,
	name       TEXT NOT NULL,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);

CREATE TABLE settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
) WITHOUT ROWID;

-- The last number of every start of the feeder, so that a report sent twice counts once.
CREATE TABLE seen (
	run TEXT PRIMARY KEY,
	seq INTEGER NOT NULL,
	at  INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE devices (
	id         INTEGER PRIMARY KEY,
	mac        TEXT NOT NULL UNIQUE,
	net        TEXT NOT NULL,
	ip         TEXT NOT NULL DEFAULT '',
	lease      TEXT NOT NULL DEFAULT '',  -- name from the DHCP lease
	name       TEXT NOT NULL DEFAULT '',  -- given on the page
	kind       TEXT NOT NULL DEFAULT '',  -- chosen on the page; empty: automatic
	first_seen INTEGER NOT NULL,
	last_seen  INTEGER NOT NULL
);

-- A service, or an operator, never an address. 1 is "no details".
CREATE TABLE dests (
	id       INTEGER PRIMARY KEY,
	key      TEXT NOT NULL UNIQUE,
	kind     TEXT NOT NULL,             -- service | operator | unknown | total
	name     TEXT NOT NULL,
	resolver INTEGER NOT NULL DEFAULT 0
);
INSERT INTO dests (id, key, kind, name) VALUES (1, '', 'total', 'Nicht aufgeschlüsselt');

-- The sums, in three widths. All three are written at once; the finer ones are deleted earlier.
CREATE TABLE sums5 (                    -- slot: Unix time / 300
	slot INTEGER NOT NULL, device INTEGER NOT NULL, dest INTEGER NOT NULL,
	up INTEGER NOT NULL, down INTEGER NOT NULL, conns INTEGER NOT NULL,
	PRIMARY KEY (slot, device, dest)
) WITHOUT ROWID;
CREATE TABLE sums60 (                   -- slot: Unix time / 3600
	slot INTEGER NOT NULL, device INTEGER NOT NULL, dest INTEGER NOT NULL,
	up INTEGER NOT NULL, down INTEGER NOT NULL, conns INTEGER NOT NULL,
	PRIMARY KEY (slot, device, dest)
) WITHOUT ROWID;
CREATE TABLE sumsday (                  -- slot: number of the local day since 1970-01-01
	slot INTEGER NOT NULL, device INTEGER NOT NULL, dest INTEGER NOT NULL,
	up INTEGER NOT NULL, down INTEGER NOT NULL, conns INTEGER NOT NULL,
	PRIMARY KEY (slot, device, dest)
) WITHOUT ROWID;

-- How many seconds of a slot a feeder was counting. Without it a gap would look like silence.
CREATE TABLE covered (
	width INTEGER NOT NULL,             -- 60 or 1440
	slot  INTEGER NOT NULL,
	seconds INTEGER NOT NULL,
	PRIMARY KEY (width, slot)
) WITHOUT ROWID;

-- Host names, only for things, per day, for a short time. An empty name stands for "further ones".
CREATE TABLE hostnames (
	id   INTEGER PRIMARY KEY,
	name TEXT NOT NULL UNIQUE           -- several, joined by |, when nobody can tell which one it was
);
CREATE TABLE hosts (
	slot INTEGER NOT NULL, device INTEGER NOT NULL, dest INTEGER NOT NULL, host INTEGER NOT NULL,
	up INTEGER NOT NULL, down INTEGER NOT NULL, conns INTEGER NOT NULL,
	PRIMARY KEY (slot, device, dest, host)
) WITHOUT ROWID;

-- What a thing has ever talked to: the basis for "new".
CREATE TABLE contacts (
	device     INTEGER NOT NULL,
	dest       INTEGER NOT NULL,
	country    TEXT NOT NULL,           -- empty for clouds, where it says nothing
	by         TEXT NOT NULL,           -- what it was recognised by
	operator   TEXT NOT NULL,
	first_seen INTEGER NOT NULL,
	last_seen  INTEGER NOT NULL,
	PRIMARY KEY (device, dest, country)
) WITHOUT ROWID;

-- Networks nobody could name, for a week, only for things.
CREATE TABLE unnamed (
	device     INTEGER NOT NULL,
	net        TEXT NOT NULL,
	class      TEXT NOT NULL,
	host       TEXT NOT NULL,
	up INTEGER NOT NULL, down INTEGER NOT NULL,
	first_seen INTEGER NOT NULL,
	last_seen  INTEGER NOT NULL,
	PRIMARY KEY (device, net, class)
) WITHOUT ROWID;

CREATE TABLE events (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	rule    TEXT NOT NULL,              -- new_device | new_dest | upload | foreign_dns
	device  INTEGER NOT NULL,
	at      INTEGER NOT NULL,
	last    INTEGER NOT NULL,
	state   TEXT NOT NULL,              -- open | ok
	learning INTEGER NOT NULL,          -- happened while learning, no message
	message TEXT NOT NULL,              -- '' none | sent: queued | held: too many already
	data    TEXT NOT NULL
);
CREATE INDEX events_device ON events (device, rule, at);

-- What "Ist in Ordnung" has taught.
CREATE TABLE allowed (
	device INTEGER NOT NULL,
	rule   TEXT NOT NULL,
	key    TEXT NOT NULL,
	PRIMARY KEY (device, rule, key)
) WITHOUT ROWID;

-- One row per message and channel, so that a failed one is seen and one that waits survives a restart.
CREATE TABLE messages (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	channel    TEXT NOT NULL,
	reason     TEXT NOT NULL,
	title      TEXT NOT NULL,
	body       TEXT NOT NULL,
	state      TEXT NOT NULL,             -- waiting | sent | failed
	tries      INTEGER NOT NULL DEFAULT 0,
	error      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	next_at    TEXT NOT NULL
);
CREATE INDEX messages_state ON messages (state, next_at);
