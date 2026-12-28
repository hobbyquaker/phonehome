-- Keys for dashboards, made on the page. Only the hash of a key is stored.
CREATE TABLE read_tokens (
	id         INTEGER PRIMARY KEY AUTOINCREMENT, -- never used twice: a page that is still open must not delete a newer one
	name       TEXT NOT NULL COLLATE NOCASE UNIQUE,
	token_hash TEXT NOT NULL UNIQUE,
	devices    INTEGER NOT NULL, -- 1: single devices too
	created_at TEXT NOT NULL,
	used_at    TEXT NOT NULL DEFAULT ''
);
